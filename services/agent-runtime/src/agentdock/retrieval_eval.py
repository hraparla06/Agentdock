"""Evaluate ranked search results from a saved AgentDock corpus index."""

import argparse
import json
import sqlite3
from pathlib import Path

from .corpus import read_snapshot, search_snapshot

MAX_CASE_FILE_BYTES = 1024 * 1024
MAX_CASES = 1000


def _load_cases(path: Path) -> list:
    with path.open("rb") as contents:
        data = contents.read(MAX_CASE_FILE_BYTES + 1)
    if len(data) > MAX_CASE_FILE_BYTES:
        raise ValueError(f"cases file must be at most {MAX_CASE_FILE_BYTES} bytes")
    try:
        cases = json.loads(data.decode("utf-8"))
    except (ValueError, RecursionError) as error:
        raise ValueError(f"invalid cases JSON: {error}") from error
    if not isinstance(cases, list) or not 1 <= len(cases) <= MAX_CASES:
        raise ValueError(f"cases must be a nonempty JSON array of up to {MAX_CASES} items")
    return cases


def evaluate(index: Path, cases_path: Path, *, limit: int = 5, context_lines: int = 0) -> dict:
    """Measure recall and mean reciprocal rank at the requested result limit."""
    if type(limit) is not int or not 1 <= limit <= 20:
        raise ValueError("limit must be between 1 and 20")
    if type(context_lines) is not int or not 0 <= context_lines <= 3:
        raise ValueError("context lines must be between 0 and 3")

    diagnostics = []
    hits = 0
    reciprocal_rank_sum = 0.0
    cases = _load_cases(cases_path)
    with read_snapshot(index) as connection:
        for number, case in enumerate(cases, 1):
            if not isinstance(case, dict) or case.keys() != {"query", "source", "line"}:
                raise ValueError(f"case {number}: expected query, source and line fields")
            query, source, line = case["query"], case["source"], case["line"]
            if (not isinstance(query, str) or not isinstance(source, str) or not source.strip()
                    or "\0" in source or type(line) is not int or line < 1):
                raise ValueError(f"case {number}: expected a query, a source path and a positive line number")
            try:
                source = str((cases_path.parent / source).resolve())
                passages = search_snapshot(connection, query, limit=limit, context_lines=context_lines)
            except (OSError, ValueError, sqlite3.Error) as error:
                raise ValueError(f"case {number}: {error}") from error
            rank = next((
                position
                for position, passage in enumerate(passages, 1)
                if passage["source"] == source and passage["start_line"] <= line <= passage["end_line"]
            ), None)
            if rank is not None:
                hits += 1
                reciprocal_rank_sum += 1 / rank
            diagnostics.append({
                "query": query,
                "source": source,
                "line": line,
                "rank": rank,
                "results": [
                    {key: passage[key] for key in ("source", "start_line", "end_line")}
                    for passage in passages
                ],
            })
    return {
        "limit": limit,
        "context_lines": context_lines,
        "case_count": len(diagnostics),
        "recall_at_k": hits / len(diagnostics),
        "mrr_at_k": reciprocal_rank_sum / len(diagnostics),
        "cases": diagnostics,
    }


def main() -> None:
    parser = argparse.ArgumentParser(
        description=__doc__,
        epilog=(
            'Use a UTF-8 JSON array such as [{"query":"lease fencing","source":"notes.md","line":3}]. '
            'Source paths are absolute or relative to the cases file. '
            'Lines are one-based. A result counts as a hit when its source and inclusive line range '
            'cover the expected line. The JSON report gives recall and mean reciprocal rank at the '
            'requested limit, with null ranks for misses.'
        ),
    )
    parser.add_argument("index", type=Path, help="saved corpus index")
    parser.add_argument("cases", type=Path, help=f"JSON cases file (up to {MAX_CASES} cases)")
    parser.add_argument("--limit", type=int, default=5, help="results per query (1–20, default 5)")
    parser.add_argument("--context-lines", type=int, default=0,
                        help="neighboring lines on each side (0–3, default 0)")
    args = parser.parse_args()
    try:
        result = evaluate(args.index, args.cases, limit=args.limit, context_lines=args.context_lines)
    except (OSError, ValueError, sqlite3.Error) as error:
        parser.error(str(error))
    print(json.dumps(result, ensure_ascii=True, indent=2))


if __name__ == "__main__":
    main()
