"""Standard-library client for the AgentDock loopback workflow API."""

import http.client
import ipaddress
import json
import math
import re
import time
from urllib.parse import urlsplit

DEFAULT_URL = "http://127.0.0.1:8080"
MAX_REQUEST_BYTES = 32 << 10
MAX_RESPONSE_BYTES = 1 << 20

_WORKFLOW_ID = re.compile(r"[a-z][a-z0-9_-]{0,63}")
_RUN_ID = re.compile(r"[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}")
_REQUEST_KEY = re.compile(r"[A-Za-z0-9._~-]{1,128}")
_ERROR_CODE = re.compile(r"[A-Z][A-Z0-9_]{0,127}")
_DEFINITION_HASH = re.compile(r"[0-9a-f]{64}")
_TERMINAL_STATES = frozenset({"SUCCEEDED", "FAILED", "CANCELED"})
_RUN_STATES = _TERMINAL_STATES | {"QUEUED", "RUNNING"}


class WorkflowClientError(Exception):
    """Base error for a failed gateway call."""


class WorkflowAPIError(WorkflowClientError):
    """The gateway returned an unsuccessful HTTP status."""

    def __init__(self, status: int, code: str | None):
        self.status = status
        self.code = code
        super().__init__(f"gateway returned HTTP {status}" + (f" ({code})" if code else ""))


class WorkflowProtocolError(WorkflowClientError):
    """The gateway returned an invalid or oversized success payload."""


class WorkflowTransportError(WorkflowClientError):
    """A network or HTTP transport failure prevented a response."""


class WorkflowTimeout(WorkflowClientError, TimeoutError):
    """The wait deadline elapsed before the run reached a terminal state."""

    def __init__(self, run_id: str):
        self.run_id = run_id
        super().__init__(f"run {run_id} did not finish before the wait deadline")


def _matches(pattern: re.Pattern, value: object) -> bool:
    return isinstance(value, str) and pattern.fullmatch(value) is not None


def _valid_version(version: object) -> bool:
    return type(version) is int and 1 <= version <= 2147483647


def _positive_seconds(value: float, name: str) -> float:
    if type(value) not in {int, float}:
        raise ValueError(f"{name} must be finite and positive")
    try:
        seconds = float(value)
    except OverflowError as error:
        raise ValueError(f"{name} must be finite and positive") from error
    if not math.isfinite(seconds) or seconds <= 0:
        raise ValueError(f"{name} must be finite and positive")
    return seconds


def _loopback_address(base_url: str) -> tuple[str, int]:
    if not isinstance(base_url, str) or any(char.isspace() for char in base_url):
        raise ValueError("gateway URL must specify an HTTP loopback address")
    try:
        url = urlsplit(base_url)
        host = url.hostname
        port = url.port
        loopback = host == "localhost" or (host is not None and ipaddress.ip_address(host).is_loopback)
    except ValueError as error:
        raise ValueError("gateway URL must specify an HTTP loopback address") from error
    if (url.scheme != "http" or not loopback or url.username is not None
            or url.path not in {"", "/"} or "?" in base_url or "#" in base_url or port == 0):
        raise ValueError("gateway URL must specify an HTTP loopback address")
    return host, 80 if port is None else port


def _encode_request(payload: dict | None) -> bytes | None:
    if payload is None:
        return None
    try:
        body = json.dumps(payload, ensure_ascii=True, allow_nan=False, separators=(",", ":")).encode("ascii")
    except (TypeError, ValueError, RecursionError) as error:
        raise ValueError("request must be JSON serializable") from error
    if len(body) > MAX_REQUEST_BYTES:
        raise ValueError(f"request must be at most {MAX_REQUEST_BYTES} bytes")
    return body


def _reject_nonfinite(value: str) -> None:
    raise ValueError(f"{value} is not a valid JSON constant")


def _read_json(response: http.client.HTTPResponse) -> dict:
    content_type = response.getheader("Content-Type", "").split(";", 1)[0].strip().lower()
    if content_type != "application/json":
        raise WorkflowProtocolError("gateway response must be application/json")
    data = response.read(MAX_RESPONSE_BYTES + 1)
    if len(data) > MAX_RESPONSE_BYTES:
        raise WorkflowProtocolError(f"gateway response exceeds {MAX_RESPONSE_BYTES} bytes")
    try:
        payload = json.loads(data.decode("utf-8"), parse_constant=_reject_nonfinite)
    except (ValueError, RecursionError) as error:
        raise WorkflowProtocolError("gateway returned invalid JSON") from error
    if not isinstance(payload, dict):
        raise WorkflowProtocolError("gateway response must be a JSON object")
    return payload


def _error_code(response: http.client.HTTPResponse) -> str | None:
    try:
        payload = _read_json(response).get("error")
    except WorkflowProtocolError:
        return None
    if isinstance(payload, dict) and _matches(_ERROR_CODE, payload.get("code")):
        return payload["code"]
    return None


def _validate_run(run: dict, *, run_id: str | None = None, workflow_id: str | None = None,
                  version: int | None = None) -> dict:
    state = run.get("state")
    if (not _matches(_RUN_ID, run.get("id"))
            or not _matches(_WORKFLOW_ID, run.get("workflow_id"))
            or not _valid_version(run.get("workflow_version"))
            or not isinstance(state, str) or state not in _RUN_STATES
            or not isinstance(run.get("inputs"), dict)
            or not isinstance(run.get("created_at"), str)
            or (run_id is not None and run["id"].lower() != run_id.lower())
            or (workflow_id is not None and run["workflow_id"] != workflow_id)
            or (version is not None and run["workflow_version"] != version)):
        raise WorkflowProtocolError("gateway returned an invalid run")
    return run


class WorkflowClient:
    """Register, submit, inspect, wait for, and cancel local workflow runs."""

    def __init__(self, base_url: str = DEFAULT_URL, *, timeout: float = 5.0):
        self._host, self._port = _loopback_address(base_url)
        self._timeout = _positive_seconds(timeout, "timeout")

    def register_workflow(self, workflow_id: str, definition: dict | str, *, version: int = 1) -> dict:
        """Register an immutable workflow definition as JSON or supported YAML."""
        if not _matches(_WORKFLOW_ID, workflow_id) or not _valid_version(version):
            raise ValueError("invalid workflow ID or version")
        if not isinstance(definition, (dict, str)):
            raise ValueError("workflow definition must be a JSON object or a YAML string")
        result = self._request("POST", "/v1/workflows", 201, payload={
            "id": workflow_id, "version": version, "definition": definition,
        })
        if (result.get("id") != workflow_id
                or not _valid_version(result.get("version")) or result["version"] != version
                or not _matches(_DEFINITION_HASH, result.get("definition_hash"))):
            raise WorkflowProtocolError("gateway returned invalid workflow registration")
        return result

    def submit_run(self, workflow_id: str, *, version: int, inputs: dict, idempotency_key: str) -> dict:
        """Submit a run with a caller-selected key that can be reused on retry."""
        if not _matches(_WORKFLOW_ID, workflow_id) or not _valid_version(version):
            raise ValueError("invalid workflow ID or version")
        if not isinstance(inputs, dict) or not _matches(_REQUEST_KEY, idempotency_key):
            raise ValueError("run requires a JSON inputs object and a valid idempotency key")
        run = self._request("POST", f"/v1/workflows/{workflow_id}/runs", 200, payload={
            "workflow_version": version, "inputs": inputs,
        }, idempotency_key=idempotency_key)
        return _validate_run(run, workflow_id=workflow_id, version=version)

    def get_run(self, run_id: str) -> dict:
        """Return the latest saved state and any included execution details."""
        return self._get_run(run_id)

    def cancel_run(self, run_id: str) -> dict:
        """Request cancellation. Inspect the run to observe its terminal state."""
        if not _matches(_RUN_ID, run_id):
            raise ValueError("invalid run ID")
        result = self._request("POST", f"/v1/runs/{run_id}/cancel", 202)
        if result.get("status") != "cancel_requested":
            raise WorkflowProtocolError("gateway returned invalid cancellation status")
        return result

    def wait_for_run(self, run_id: str, *, timeout: float = 60.0, poll_interval: float = 0.5) -> dict:
        """Poll until success, failure, cancellation, or the wait deadline."""
        deadline = time.monotonic() + _positive_seconds(timeout, "timeout")
        interval = _positive_seconds(poll_interval, "poll interval")
        remaining = deadline - time.monotonic()
        while remaining > 0:
            try:
                run = self._get_run(run_id, timeout=min(self._timeout, remaining))
            except WorkflowTransportError as error:
                if time.monotonic() >= deadline:
                    raise WorkflowTimeout(run_id) from error
                raise
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                break
            if run["state"] in _TERMINAL_STATES:
                return run
            time.sleep(min(interval, remaining))
            remaining = deadline - time.monotonic()
        raise WorkflowTimeout(run_id)

    def _get_run(self, run_id: str, *, timeout: float | None = None) -> dict:
        if not _matches(_RUN_ID, run_id):
            raise ValueError("invalid run ID")
        run = self._request("GET", f"/v1/runs/{run_id}", 200, timeout=timeout)
        return _validate_run(run, run_id=run_id)

    def _request(self, method: str, path: str, expected_status: int, *, payload: dict | None = None,
                 idempotency_key: str | None = None, timeout: float | None = None) -> dict:
        body = _encode_request(payload)
        headers = {"Accept": "application/json"}
        if body is not None:
            headers["Content-Type"] = "application/json"
        if idempotency_key is not None:
            headers["Idempotency-Key"] = idempotency_key
        connection = http.client.HTTPConnection(
            self._host, self._port, timeout=self._timeout if timeout is None else timeout,
        )
        try:
            connection.request(method, path, body=body, headers=headers)
            with connection.getresponse() as response:
                if response.status != expected_status:
                    raise WorkflowAPIError(response.status, _error_code(response))
                return _read_json(response)
        except (OSError, http.client.HTTPException) as error:
            raise WorkflowTransportError(f"gateway {method} {path} failed") from error
        finally:
            connection.close()
