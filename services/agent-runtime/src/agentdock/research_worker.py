"""Execute extractive research tasks against operator-supplied local sources."""

import asyncio
import json
from datetime import datetime, timezone
from pathlib import Path

from .corpus import search_index
from .research import WORDS, extractive_brief, find_passages

CAPABILITY = "local-research"
STEP = "research.extractive.v1"
MAX_CHECKPOINT_BYTES = 64 * 1024


def _is_checkpoint_text(value):
    if not isinstance(value, str) or not value or "\x00" in value:
        return False
    try:
        value.encode("utf-8")
    except UnicodeEncodeError:
        return False
    return True


def _valid_evidence(evidence, limit):
    if not isinstance(evidence, list) or len(evidence) > limit:
        return False
    for passage in evidence:
        if not isinstance(passage, dict) or passage.keys() != {"source", "start_line", "end_line", "text"}:
            return False
        if (not _is_checkpoint_text(passage["source"]) or not _is_checkpoint_text(passage["text"])
                or type(passage["start_line"]) is not int or type(passage["end_line"]) is not int
                or not 1 <= passage["start_line"] <= passage["end_line"]):
            return False
    return True


def _valid_checkpoint(saved, inputs, limit):
    step, checkpoint = saved
    if (step != STEP or not isinstance(checkpoint, dict)
            or checkpoint.keys() != {"input", "output", "skipped"}
            or checkpoint["input"] != inputs or checkpoint["skipped"] is not False):
        return False
    output = checkpoint["output"]
    if not isinstance(output, dict) or output.keys() != {"evidence", "findings"}:
        return False
    evidence = output["evidence"]
    if not _valid_evidence(evidence, limit) or output != extractive_brief(evidence):
        return False
    return all(type(finding["citation"]) is int for finding in output["findings"])


async def run_once(coordinator, sources: list[Path], *, index: Path | None = None) -> bool:
    """Claim at most one task and publish a cited brief through its checkpoint."""
    if index is None and not sources:
        raise ValueError("configure research source files or a corpus index")
    if index is not None and sources:
        raise ValueError("configure either research source files or a corpus index")

    claim = await coordinator.claim()
    if claim is None:
        return False

    definition = claim.definition
    if (not isinstance(definition, dict) or definition.get("type") != "research"
            or definition.keys() - {"id", "type", "depends_on", "input"}
            or definition.get("depends_on", []) != []):
        raise ValueError("unsupported research task definition")

    inputs = definition.get("input")
    if not isinstance(inputs, dict) or inputs.keys() - {"query", "limit", "context_lines"}:
        raise ValueError("research input accepts only query, limit, and context_lines")

    query = inputs.get("query")
    limit = inputs.get("limit", 5)
    context_lines = inputs.get("context_lines", 0)
    if (not _is_checkpoint_text(query) or len(query) > 1000 or not WORDS.search(query)
            or type(limit) is not int or not 1 <= limit <= 20
            or type(context_lines) is not int or not 0 <= context_lines <= 3):
        raise ValueError("provide a searchable query up to 1000 characters, a limit of 1–20, "
                         "and 0–3 context lines")

    active = await coordinator.start(claim.handle)
    saved = await coordinator.read(active.handle)
    if saved is None:
        # Leave time for both checkpoint and completion RPC deadlines.
        budget = (active.expires_at - datetime.now(timezone.utc)).total_seconds() - 6
        if budget <= 0:
            raise TimeoutError("lease has insufficient time for local research")
        if index is None:
            search = asyncio.to_thread(find_passages, query, sources, limit=limit, context_lines=context_lines)
        else:
            search = asyncio.to_thread(search_index, index, query, limit=limit, context_lines=context_lines)
        passages = await asyncio.wait_for(search, timeout=budget)
        if not _valid_evidence(passages, limit):
            raise ValueError("research passages must contain valid UTF-8 text without NUL characters")
        checkpoint = {"input": inputs, "output": extractive_brief(passages), "skipped": False}
        # The limit is a maximum. Keep higher-ranked passages when transport is full.
        while len(json.dumps(checkpoint, allow_nan=False).encode()) > MAX_CHECKPOINT_BYTES:
            passages.pop()
            checkpoint["output"] = extractive_brief(passages)
        await coordinator.save(active.handle, STEP, checkpoint)
    elif not _valid_checkpoint(saved, inputs, limit):
        raise ValueError("unexpected research checkpoint")

    await coordinator.complete(active.handle)
    return True
