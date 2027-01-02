"""Evaluate ranked search results from a saved AgentDock corpus index."""

import argparse
import json
import sqlite3
from functools import partial
from pathlib import Path

from .corpus import read_snapshot, search_snapshot
from .research import load_sources, rank_passages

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
    normalized_cases = []
    for number, case in enumerate(cases, 1):
        if not isinstance(case, dict) or case.keys() != {"query", "source", "line"}:
            raise ValueError(f"case {number}: expected query, source and line fields")
        query, source, line = case["query"], case["source"], case["line"]
        if (not isinstance(query, str) or not isinstance(source, str) or not source.strip()
                or "\0" in source or type(line) is not int or line < 1):
            raise ValueError(f"case {number}: expected a query, a source path and a positive line number")
        try:
            source = str((path.parent / source).resolve())
        except (OSError, ValueError) as error:
            raise ValueError(f"case {number}: {error}") from error
        normalized_cases.append({"query": query, "source": source, "line": line})
    return normalized_cases


def evaluate(index: Path, cases_path: Path, *, limit: int = 5, context_lines: int = 0,
             against_files: list[Path] | None = None) -> dict:
    """Measure recall and mean reciprocal rank at the requested result limit."""
    if type(limit) is not int or not 1 <= limit <= 20:
        raise ValueError("limit must be between 1 and 20")
    if type(context_lines) is not int or not 0 <= context_lines <= 3:
        raise ValueError("context lines must be between 0 and 3")

    cases = _load_cases(cases_path)
    with read_snapshot(index) as connection:
        report = _score(cases, partial(search_snapshot, connection), limit, context_lines)
    if against_files is not None:
        documents = load_sources(against_files)
        report["file_baseline"] = _score(
            cases, partial(rank_passages, documents=documents), limit, context_lines,
        )
    return report


def _score(cases, search, limit, context_lines):
    diagnostics = []
    hits = 0
    reciprocal_rank_sum = 0.0
    for number, case in enumerate(cases, 1):
        try:
            passages = search(case["query"], limit=limit, context_lines=context_lines)
        except (OSError, ValueError, sqlite3.Error) as error:
            raise ValueError(f"case {number}: {error}") from error
        rank = next((
            position
            for position, passage in enumerate(passages, 1)
            if passage["source"] == case["source"]
            and passage["start_line"] <= case["line"] <= passage["end_line"]
        ), None)
        if rank is not None:
            hits += 1
            reciprocal_rank_sum += 1 / rank
        diagnostics.append({
            **case,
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


def _minimum(value: str) -> float:
    try:
        minimum = float(value)
    except ValueError as error:
        raise argparse.ArgumentTypeError("expected a number between 0 and 1") from error
    if not 0 <= minimum <= 1:
        raise argparse.ArgumentTypeError("expected a finite number between 0 and 1")
    return minimum


def main() -> None:
    parser = argparse.ArgumentParser(
        description=__doc__,
        epilog=(
            'Use a UTF-8 JSON array such as [{"query":"lease fencing","source":"notes.md","line":3}]. '
            'Source paths are absolute or relative to the cases file. '
            'Lines are one-based. A result counts as a hit when its source and inclusive line range '
            'cover the expected line. The JSON report gives recall and mean reciprocal rank at the '
            'requested limit, with null ranks for misses. '
            'Exit status 1 means an index quality threshold failed. Exit status 2 means invalid input.'
        ),
    )
    parser.add_argument("index", type=Path, help="saved corpus index")
    parser.add_argument("cases", type=Path, help=f"JSON cases file (up to {MAX_CASES} cases)")
    parser.add_argument("--limit", type=int, default=5, help="results per query (1–20, default 5)")
    parser.add_argument("--context-lines", type=int, default=0,
                        help="neighboring lines on each side (0–3, default 0)")
    parser.add_argument("--min-recall", type=_minimum, help="minimum indexed recall at the result limit (0–1)")
    parser.add_argument("--min-mrr", type=_minimum, help="minimum indexed MRR at the result limit (0–1)")
    parser.add_argument("--against-files", nargs="+", type=Path, metavar="SOURCE",
                        help="also score file-based retrieval over the supplied source files")
    args = parser.parse_args()
    try:
        result = evaluate(args.index, args.cases, limit=args.limit, context_lines=args.context_lines,
                          against_files=args.against_files)
    except (OSError, ValueError, sqlite3.Error) as error:
        parser.error(str(error))
    thresholds = {"recall_at_k": args.min_recall, "mrr_at_k": args.min_mrr}
    checks = {
        metric: {"minimum": minimum, "passed": result[metric] >= minimum}
        for metric, minimum in thresholds.items() if minimum is not None
    }
    passed = all(check["passed"] for check in checks.values())
    if checks:
        result["quality_gate"] = {"passed": passed, "checks": checks}
    print(json.dumps(result, ensure_ascii=True, indent=2))
    if not passed:
        raise SystemExit(1)


if __name__ == "__main__":
    main()
