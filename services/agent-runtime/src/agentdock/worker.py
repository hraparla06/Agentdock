"""Execute a bounded, replay-safe model fixture through a coordinator."""

from datetime import datetime, timezone

from .models import ModelRequest

STEP = "fixture.evaluate.v1"


async def run_once(coordinator, gateway):
    claim = await coordinator.claim()
    if claim is None:
        return False
    definition = claim.definition
    if definition.get("type") != "fixture" or definition.keys() - {
        "id", "type", "depends_on", "input"
    } or definition.get("depends_on"):
        raise ValueError("unsupported model fixture definition")
    inputs = definition.get("input")
    if (not isinstance(inputs, dict) or inputs.keys() != {"prompt"}
            or not isinstance(inputs["prompt"], str) or not inputs["prompt"]):
        raise ValueError("model fixture requires a literal prompt")
    active = await coordinator.start(claim.handle)
    saved = await coordinator.read(active.handle)
    if saved is None:
        budget = (active.expires_at - datetime.now(timezone.utc)).total_seconds() - 2
        if budget <= 0:
            raise TimeoutError("lease has insufficient time for a model request")
        output = await gateway.generate(ModelRequest(inputs["prompt"], {"summary": str}),
                                        timeout=min(45, budget))
        await coordinator.save(active.handle, STEP, {
            "input": inputs, "output": output, "skipped": False,
        })
    elif saved[0] != STEP or not isinstance(saved[1], dict):
        raise ValueError("unexpected fixture checkpoint")
    await coordinator.complete(active.handle)
    return True
