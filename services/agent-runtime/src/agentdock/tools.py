"""Local fixture effects with durable, idempotent execution."""

import asyncio
import sqlite3
from contextlib import closing
from uuid import UUID

STEP = "fixture.count.v1"
TOOL = "fixture-counter"


class FixtureCounter:
    def __init__(self, path):
        self.path = path
        with closing(sqlite3.connect(path, timeout=2)) as db, db:
            db.execute("""
                CREATE TABLE IF NOT EXISTS effects (
                    operation_id TEXT PRIMARY KEY,
                    count INTEGER NOT NULL
                )
            """)

    def lookup(self, operation_id):
        operation_id = str(UUID(operation_id))
        with closing(sqlite3.connect(self.path, timeout=2)) as db:
            row = db.execute(
                "SELECT count FROM effects WHERE operation_id = ?", (operation_id,)
            ).fetchone()
        return None if row is None else {"count": row[0]}

    def apply(self, operation_id, count):
        operation_id = str(UUID(operation_id))
        if type(count) is not int or not 1 <= count <= 1_000_000:
            raise ValueError("fixture count must be an integer between 1 and 1000000")
        with closing(sqlite3.connect(self.path, timeout=2)) as db, db:
            db.execute(
                "INSERT INTO effects VALUES (?, ?) ON CONFLICT (operation_id) DO NOTHING",
                (operation_id, count),
            )
            (saved,) = db.execute(
                "SELECT count FROM effects WHERE operation_id = ?", (operation_id,)
            ).fetchone()
            if saved != count:
                raise ValueError("fixture operation already used different arguments")
        return {"count": saved}


async def run_tool_once(coordinator, provider: FixtureCounter):
    claim = await coordinator.claim()
    if claim is None:
        return False
    definition = claim.definition
    args = definition.get("input")
    if (definition.get("type") != "fixture" or definition.get("depends_on")
            or not isinstance(args, dict) or args.keys() != {"count"}
            or type(args["count"]) is not int or not 1 <= args["count"] <= 1_000_000):
        raise ValueError("invalid counter fixture")
    active = await coordinator.start(claim.handle)
    operation = await coordinator.claim_tool(active.handle, STEP, TOOL, args)
    if operation.disposition != "complete":
        if operation.disposition not in {"execute", "reconcile"}:
            raise RuntimeError("unknown fixture operation disposition")
        # This provider can safely accept the same operation ID concurrently.
        result = await asyncio.to_thread(provider.lookup, operation.operation_id)
        if result is None:
            result = await asyncio.to_thread(provider.apply, operation.operation_id, args["count"])
        if result != args:
            raise ValueError("fixture effect does not match the operation arguments")
        operation = await coordinator.finish_tool(active.handle, STEP, TOOL, args, result)
    if operation.disposition != "complete" or operation.result != args:
        raise RuntimeError("coordinator did not confirm the fixture result")
    await coordinator.save(active.handle, STEP, {"output": operation.result})
    await coordinator.complete(active.handle)
    return True
