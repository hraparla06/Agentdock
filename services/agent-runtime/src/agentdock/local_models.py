"""Local, non-streaming Ollama and llama.cpp adapters."""

import asyncio
import json
from urllib.parse import urlsplit

from .models import ModelRequest, ProviderReply


class ProviderFailure(RuntimeError):
    """A model provider was unavailable or returned an invalid response."""


async def post_json(url, body):
    data = json.dumps(body).encode()
    try:
        client = await asyncio.create_subprocess_exec(
            "curl", "--disable", "--noproxy", "*", "--silent", "--fail",
            "--max-time", "60", "--max-filesize", "1048576",
            "--header", "Content-Type: application/json", "--data-binary", "@-", url,
            stdin=asyncio.subprocess.PIPE, stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.DEVNULL,
        )
    except OSError as exc:
        raise ProviderFailure("local HTTP client unavailable") from exc
    try:
        output, _ = await client.communicate(data)
    except asyncio.CancelledError:
        try:
            client.kill()
        except ProcessLookupError:
            pass
        await client.wait()
        raise
    if client.returncode:
        raise ProviderFailure("local model request failed")
    try:
        return json.loads(output)
    except ValueError as exc:
        raise ProviderFailure("local model returned invalid JSON") from exc


class LocalProvider:
    def __init__(self, backend, model, *, endpoint=None, post=post_json):
        defaults = {"ollama": "http://127.0.0.1:11434", "llama.cpp": "http://127.0.0.1:8081"}
        if backend not in defaults or not model.strip():
            raise ValueError("specify an installed backend and model")
        endpoint = endpoint or defaults[backend]
        parsed = urlsplit(endpoint)
        if (parsed.scheme != "http" or parsed.hostname not in {"127.0.0.1", "::1"}
                or parsed.username is not None or parsed.path not in {"", "/"}
                or parsed.query or parsed.fragment):
            raise ValueError("model endpoint must be an HTTP loopback origin")
        self._backend, self._model = backend, model
        self._endpoint, self._post = endpoint.rstrip("/"), post

    async def generate(self, request: ModelRequest):
        kinds = {str: "string", int: "integer", float: "number", bool: "boolean",
                 dict: "object", list: "array"}
        if any(kind not in kinds for kind in request.fields.values()):
            raise ValueError("unsupported field type")
        schema = {
            "type": "object",
            "properties": {name: {"type": kinds[kind]} for name, kind in request.fields.items()},
            "required": list(request.fields),
            "additionalProperties": False,
        }
        instruction = f"Return only JSON matching this schema: {json.dumps(schema)}"
        if self._backend == "ollama":
            url = self._endpoint + "/api/generate"
            body = {"model": self._model, "prompt": request.prompt, "system": instruction,
                    "format": schema, "stream": False}
        else:
            url = self._endpoint + "/v1/chat/completions"
            body = {"model": self._model, "stream": False,
                    "response_format": {"type": "json_object"},
                    "messages": [{"role": "system", "content": instruction},
                                 {"role": "user", "content": request.prompt}]}
        result = await self._post(url, body)
        try:
            content = (result["response"] if self._backend == "ollama"
                       else result["choices"][0]["message"]["content"])
            decoded = json.loads(content)
        except (KeyError, IndexError, TypeError, ValueError) as exc:
            raise ProviderFailure("model returned an invalid structured response") from exc
        if not isinstance(decoded, dict):
            raise ProviderFailure("model returned a non-object response")
        if self._backend == "ollama":
            usage, input_key, output_key = result, "prompt_eval_count", "eval_count"
        else:
            usage, input_key, output_key = result.get("usage"), "prompt_tokens", "completion_tokens"
        return ProviderReply(decoded, token_count(usage, input_key), token_count(usage, output_key))


def token_count(usage, name):
    value = usage.get(name) if isinstance(usage, dict) else None
    return value if type(value) is int and value >= 0 else None
