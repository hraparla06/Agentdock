"""Bounded model execution with a deterministic offline provider."""

import asyncio
from collections.abc import Mapping
from dataclasses import dataclass
from typing import Protocol


class ModelBusy(RuntimeError):
    """The model gateway has no available execution slot."""


@dataclass(frozen=True)
class ModelRequest:
    prompt: str
    fields: Mapping[str, type]


@dataclass(frozen=True)
class ProviderReply:
    result: Mapping[str, object]
    input_tokens: int | None = None
    output_tokens: int | None = None


class ModelProvider(Protocol):
    async def generate(self, request: ModelRequest) -> Mapping[str, object] | ProviderReply: ...


class FixtureProvider:
    def __init__(self, result: Mapping[str, object]):
        self._result = dict(result)

    async def generate(self, request: ModelRequest) -> Mapping[str, object]:
        return dict(self._result)


@dataclass(frozen=True)
class ModelUsage:
    succeeded: int
    failed: int
    timed_out: int
    cancelled: int
    rejected: int
    in_flight: int
    queued: int
    input_tokens: int
    output_tokens: int
    replies_with_token_counts: int


class ModelGateway:
    """Bound admitted work and include queue time in the request deadline."""

    def __init__(self, provider: ModelProvider, *, concurrency: int, queue_limit: int = 0):
        if concurrency < 1 or queue_limit < 0:
            raise ValueError("concurrency must be positive and queue limit nonnegative")
        self._provider = provider
        self._capacity = concurrency + queue_limit
        self._slots = asyncio.Semaphore(concurrency)
        self._admitted = 0
        self._active = 0
        self._input_tokens = self._output_tokens = self._replies_with_token_counts = 0
        self._succeeded = self._failed = self._timed_out = self._cancelled = self._rejected = 0

    @property
    def usage(self) -> ModelUsage:
        return ModelUsage(
            self._succeeded, self._failed, self._timed_out, self._cancelled,
            self._rejected, self._active, self._admitted - self._active,
            self._input_tokens, self._output_tokens, self._replies_with_token_counts,
        )

    async def generate(self, request: ModelRequest, *, timeout: float) -> dict[str, object]:
        if self._admitted >= self._capacity:
            self._rejected += 1
            raise ModelBusy("model capacity exhausted")
        fields = dict(request.fields)
        snapshot = ModelRequest(request.prompt, fields.copy())
        self._admitted += 1
        try:
            async with asyncio.timeout(timeout):
                async with self._slots:
                    self._active += 1
                    try:
                        reply = await self._provider.generate(snapshot)
                        if isinstance(reply, ProviderReply):
                            if reply.input_tokens is not None or reply.output_tokens is not None:
                                self._replies_with_token_counts += 1
                                self._input_tokens += reply.input_tokens or 0
                                self._output_tokens += reply.output_tokens or 0
                            result = dict(reply.result)
                        else:
                            result = dict(reply)
                        if result.keys() != fields.keys() or any(
                            type(result[name]) is not kind for name, kind in fields.items()
                        ):
                            raise ValueError("provider result does not match the requested fields")
                    finally:
                        self._active -= 1
            self._succeeded += 1
            return result
        except TimeoutError:
            self._timed_out += 1
            raise
        except asyncio.CancelledError:
            self._cancelled += 1
            raise
        except Exception:
            self._failed += 1
            raise
        finally:
            self._admitted -= 1


class ModelRouter:
    """Discover configured capabilities and dispatch to an explicit model."""

    def __init__(self, routes: Mapping[str, tuple[ModelGateway, frozenset[str]]]):
        self._routes = dict(routes)

    def available(self, capability: str) -> tuple[str, ...]:
        return tuple(sorted(
            name for name, (_, supported) in self._routes.items() if capability in supported
        ))

    async def generate(
        self, model: str, capability: str, request: ModelRequest, *, timeout: float
    ) -> dict[str, object]:
        route = self._routes.get(model)
        if route is None or capability not in route[1]:
            raise LookupError("model is not configured for the requested capability")
        return await route[0].generate(request, timeout=timeout)
