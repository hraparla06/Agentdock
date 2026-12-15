"""WorkerCoordinator client for an isolated local fixture runner."""

import json
from types import SimpleNamespace

SERVICE = "/agentdock.worker.v1.WorkerCoordinator/"
CAPABILITY = "model-fixture"


class WorkerRPC:
    def __init__(self, channel, messages, worker_id, *, capability=CAPABILITY, token=None):
        self._capability = capability
        self._worker_id = worker_id
        self._messages = messages
        self._calls = {}
        for name, response in (
            ("RegisterWorker", "RegisterWorkerResponse"), ("ClaimTask", "ClaimTaskResponse"),
            ("StartTask", "StartTaskResponse"), ("ReadCheckpoint", "CheckpointResponse"),
            ("SaveCheckpoint", "CheckpointResponse"), ("CompleteTask", "CompleteTaskResponse"),
            ("ClaimToolOperation", "ToolOperationResponse"),
            ("FinishToolOperation", "ToolOperationResponse"),
        ):
            call = channel.unary_unary(
                SERVICE + name,
                request_serializer=lambda request: request.SerializeToString(),
                response_deserializer=getattr(messages, response).FromString,
            )
            if token is None:
                self._calls[name] = call
            else:
                async def authorized(request, *, timeout, invoke=call):
                    return await invoke(request, timeout=timeout,
                                        metadata=(("authorization", "Bearer " + token),))
                self._calls[name] = authorized

    async def register(self):
        return await self._calls["RegisterWorker"](self._messages.RegisterWorkerRequest(
            worker_id=self._worker_id, capacity=1, capabilities=[self._capability]), timeout=3)

    async def claim(self):
        reply = await self._calls["ClaimTask"](self._messages.ClaimTaskRequest(
            worker_id=self._worker_id, lease_duration_ms=60000,
            required_capability=self._capability), timeout=3)
        if not reply.HasField("lease"):
            return None
        return SimpleNamespace(handle=reply.lease.handle,
                               definition=json.loads(reply.task.task_definition_json))

    async def start(self, handle):
        from datetime import timezone

        result = await self._calls["StartTask"](self._messages.StartTaskRequest(handle=handle), timeout=3)
        return SimpleNamespace(handle=result.lease.handle,
                               expires_at=result.lease.expires_at.ToDatetime(tzinfo=timezone.utc))

    async def read(self, handle):
        result = await self._calls["ReadCheckpoint"](
            self._messages.ReadCheckpointRequest(handle=handle), timeout=3)
        if not result.HasField("checkpoint"):
            return None
        return result.checkpoint.step, json.loads(result.checkpoint.result_json)

    async def save(self, handle, step, result):
        await self._calls["SaveCheckpoint"](self._messages.SaveCheckpointRequest(
            handle=handle, step=step, result_json=json.dumps(result, allow_nan=False).encode()),
            timeout=3)

    async def complete(self, handle):
        result = await self._calls["CompleteTask"](self._messages.CompleteTaskRequest(
            handle=handle, outcome=self._messages.COMPLETION_OUTCOME_SUCCEEDED), timeout=3)
        if result.state != "SUCCEEDED":
            raise RuntimeError(f"coordinator settled task as {result.state}")

    def _operation_request(self, handle, step, tool, arguments):
        return self._messages.ClaimToolOperationRequest(
            handle=handle, step=step, tool=tool,
            arguments_json=json.dumps(arguments, allow_nan=False).encode(),
        )

    def _operation_reply(self, reply):
        dispositions = {
            self._messages.TOOL_OPERATION_DISPOSITION_EXECUTE: "execute",
            self._messages.TOOL_OPERATION_DISPOSITION_RECONCILE: "reconcile",
            self._messages.TOOL_OPERATION_DISPOSITION_COMPLETE: "complete",
        }
        return SimpleNamespace(
            disposition=dispositions[reply.disposition],
            operation_id=reply.operation_id,
            result=json.loads(reply.result_json) if reply.result_json else None,
        )

    async def claim_tool(self, handle, step, tool, arguments):
        request = self._operation_request(handle, step, tool, arguments)
        return self._operation_reply(await self._calls["ClaimToolOperation"](request, timeout=3))

    async def finish_tool(self, handle, step, tool, arguments, result):
        request = self._messages.FinishToolOperationRequest(
            operation=self._operation_request(handle, step, tool, arguments),
            result_json=json.dumps(result, allow_nan=False).encode(),
        )
        return self._operation_reply(await self._calls["FinishToolOperation"](request, timeout=3))
