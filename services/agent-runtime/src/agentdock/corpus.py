"""Build and search a persistent index of explicitly supplied local documents."""

import argparse
import json
import sqlite3
from contextlib import closing, contextmanager
from itertools import groupby, zip_longest
from operator import itemgetter
from pathlib import Path
from tempfile import TemporaryDirectory

from .research import (
    MAX_BATCH_QUERIES,
    MAX_PASSAGE_CHARS,
    MAX_QUERY_CHARS,
    MAX_SOURCES,
    QUESTION_WORDS,
    WORDS,
    extractive_brief,
    load_sources,
    read_text,
    save_report,
    valid_batch_query,
)

APPLICATION_ID = 0x41444350
SCHEMA_VERSION = 1


def _connect(index: Path, mode: str) -> sqlite3.Connection:
    return sqlite3.connect(f"{index.absolute().as_uri()}?mode={mode}", uri=True)


def _check_index(connection: sqlite3.Connection) -> None:
    application_id, = connection.execute("PRAGMA application_id").fetchone()
    if application_id != APPLICATION_ID:
        raise ValueError("database is not an AgentDock corpus index")
    version, = connection.execute("PRAGMA user_version").fetchone()
    if version != SCHEMA_VERSION:
        raise ValueError(f"unsupported corpus index version: {version}")


def _source_passages(lines):
    return ((number, line) for number, line in enumerate(lines, 1) if line.strip())


def _insert_passages(connection, documents):
    rows = (
        (str(source), number, line)
        for source, lines in documents.items()
        for number, line in _source_passages(lines)
    )
    return connection.executemany(
        "INSERT INTO passages (source, line, text) VALUES (?, ?, ?)", rows,
    ).rowcount


def _write_index(index: Path, documents: dict[Path, list[str]], *, create: bool, replace_all: bool = True) -> int:
    with closing(_connect(index, "rwc" if create else "rw")) as connection, connection:
        connection.execute("BEGIN IMMEDIATE")
        if create:
            connection.execute("""
                CREATE VIRTUAL TABLE passages USING fts5(
                    source UNINDEXED, line UNINDEXED, text
                )
            """)
            connection.execute(f"PRAGMA application_id = {APPLICATION_ID}")
            connection.execute(f"PRAGMA user_version = {SCHEMA_VERSION}")
        else:
            _check_index(connection)
            if replace_all:
                connection.execute("DELETE FROM passages")
            else:
                connection.executemany("DELETE FROM passages WHERE source = ?",
                                       ((str(source),) for source in documents))
        count = _insert_passages(connection, documents)
        if not replace_all:
            total, = connection.execute("SELECT count(DISTINCT source) FROM passages").fetchone()
            if total > MAX_SOURCES:
                raise ValueError(f"corpus exceeds {MAX_SOURCES} indexed sources")
        return count


def build_index(index: Path, sources: list[Path]) -> dict[str, int]:
    """Replace the indexed snapshot with the supplied UTF-8 documents."""
    documents = load_sources(sources)
    if index.exists():
        if any(index.samefile(source) for source in documents):
            raise ValueError("the index and sources must be different files")
        count = _write_index(index, documents, create=False)
    else:
        with TemporaryDirectory(dir=index.parent) as directory:
            staged = Path(directory) / "corpus.sqlite3"
            staged.touch(mode=0o600)
            count = _write_index(staged, documents, create=True)
            index.hardlink_to(staged)
    return {"sources": len(documents), "passages": count}


def refresh_index(index: Path, sources: list[Path]) -> dict[str, int]:
    """Replace passages for the supplied files in one transaction."""
    documents = load_sources(sources)
    if index.exists() and any(index.samefile(source) for source in documents):
        raise ValueError("the index and sources must be different files")
    count = _write_index(index, documents, create=False, replace_all=False)
    return {"sources": len(documents), "passages": count}


def sync_index(index: Path, sources: list[Path]) -> dict[str, int]:
    """Reconcile the stored passages with an authoritative list of source files."""
    documents = load_sources(sources)
    desired = {str(source): lines for source, lines in documents.items()
               if any(line.strip() for line in lines)}
    with closing(_connect(index, "rw")) as connection, connection:
        connection.execute("BEGIN IMMEDIATE")
        _check_index(connection)
        if any(index.samefile(source) for source in documents):
            raise ValueError("the index and sources must be different files")
        existing = set()
        updated = set()
        with closing(connection.execute(
            "SELECT source, line, text FROM passages ORDER BY source, line",
        )) as stored:
            for source, rows in groupby(stored, key=itemgetter(0)):
                existing.add(source)
                if source in desired:
                    old_passages = ((line, text) for _, line, text in rows)
                    if any(old != new for old, new
                           in zip_longest(old_passages, _source_passages(desired[source]))):
                        updated.add(source)

        removed = existing - desired.keys()
        added = desired.keys() - existing
        connection.executemany("DELETE FROM passages WHERE source = ?",
                               ((source,) for source in removed | updated))
        _insert_passages(connection, {source: lines for source, lines in desired.items()
                                      if source in added or source in updated})
        passages, = connection.execute("SELECT count(*) FROM passages").fetchone()
    return {
        "added": len(added), "updated": len(updated), "removed": len(removed),
        "unchanged": len(desired) - len(added) - len(updated), "passages": passages,
    }


def _with_context(connection, rowid, source, line, excerpt, context_lines):
    # Index builds insert each source's nonblank lines in file order.
    nearby = dict(connection.execute("""
        SELECT line, text
        FROM passages
        WHERE rowid BETWEEN ? AND ? AND source = ?
    """, (rowid - context_lines, rowid + context_lines, source)))
    start = end = line
    for _ in range(context_lines):
        before = nearby.get(start - 1)
        if before is not None and len(before) + 1 + len(excerpt) <= MAX_PASSAGE_CHARS:
            start -= 1
            excerpt = before + "\n" + excerpt
        after = nearby.get(end + 1)
        if after is not None and len(excerpt) + 1 + len(after) <= MAX_PASSAGE_CHARS:
            end += 1
            excerpt += "\n" + after
    return start, end, excerpt


@contextmanager
def read_snapshot(index: Path):
    """Read a single committed corpus version."""
    with closing(_connect(index, "ro")) as connection:
        connection.execute("BEGIN")
        _check_index(connection)
        yield connection


def inspect_index(index: Path) -> dict:
    """Return the schema version and stored passage inventory without opening source files."""
    with read_snapshot(index) as connection:
        rows = connection.execute("""
            SELECT source, count(*), min(line), max(line)
            FROM passages
            GROUP BY source
            ORDER BY source
        """)
        sources = [
            {"source": source, "passages": count, "start_line": start, "end_line": end}
            for source, count, start, end in rows
        ]
    return {
        "schema_version": SCHEMA_VERSION,
        "source_count": len(sources),
        "passage_count": sum(source["passages"] for source in sources),
        "sources": sources,
    }


def search_index(index: Path, query: str, *, limit: int = 5, context_lines: int = 0) -> list[dict]:
    """Return ranked excerpts with one-based, inclusive source line numbers."""
    with read_snapshot(index) as connection:
        return search_snapshot(connection, query, limit=limit, context_lines=context_lines)


def search_snapshot(connection: sqlite3.Connection, query: str, *, limit: int = 5,
                    context_lines: int = 0) -> list[dict]:
    """Search an open read snapshot without opening another connection."""
    if len(query) > 1000 or not 1 <= limit <= 20:
        raise ValueError("provide a searchable query of up to 1000 characters and a limit of 1–20")
    if type(context_lines) is not int or not 0 <= context_lines <= 3:
        raise ValueError("context lines must be between 0 and 3")
    terms = set(WORDS.findall(query.lower()))
    if not terms:
        raise ValueError("provide a searchable query")
    terms = terms - QUESTION_WORDS or terms
    expression = " OR ".join(f'"{term}"' for term in sorted(terms))
    results = []
    rows = connection.execute("""
        SELECT rowid, source, line, text
        FROM passages
        WHERE passages MATCH ?
        ORDER BY bm25(passages), source, line
        LIMIT ?
    """, (expression, -1 if context_lines else limit))
    for rowid, source, line, excerpt in rows:
        start = end = line
        if context_lines:
            start, end, excerpt = _with_context(connection, rowid, source, line, excerpt, context_lines)
            if any(result["source"] == source and start <= result["end_line"]
                   and end >= result["start_line"] for result in results):
                continue
        results.append({"source": source, "start_line": start, "end_line": end, "text": excerpt})
        if len(results) == limit:
            break
    return results


def build_index_brief(index: Path, query: str, *, limit: int = 5, context_lines: int = 0) -> dict:
    """Build an extractive brief from the saved index."""
    return extractive_brief(search_index(index, query, limit=limit, context_lines=context_lines))


def build_index_batch(index: Path, queries: list[str], *,
                      limit: int = 5, context_lines: int = 0) -> list[dict]:
    """Build one extractive brief per query from a single committed snapshot."""
    if (not isinstance(queries, list) or not 1 <= len(queries) <= MAX_BATCH_QUERIES
            or any(not valid_batch_query(query) for query in queries)):
        raise ValueError(
            f"provide a JSON array of 1–{MAX_BATCH_QUERIES} searchable queries "
            f"of up to {MAX_QUERY_CHARS} characters"
        )
    with read_snapshot(index) as connection:
        return [
            {"query": query, **extractive_brief(search_snapshot(
                connection, query, limit=limit, context_lines=context_lines,
            ))}
            for query in queries
        ]


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    build = commands.add_parser("build", help="index the supplied files, replacing any previous snapshot")
    build.add_argument("index", type=Path)
    build.add_argument("sources", nargs="+", type=Path)
    refresh = commands.add_parser("refresh", help="update selected sources in an existing index")
    refresh.add_argument("index", type=Path)
    refresh.add_argument("sources", nargs="+", type=Path)
    sync = commands.add_parser("sync", help="update an index and remove omitted sources")
    sync.add_argument("index", type=Path)
    sync.add_argument("sources", nargs="+", type=Path)
    inspect = commands.add_parser("inspect", help="show the source inventory and passage counts")
    inspect.add_argument("index", type=Path)
    search = commands.add_parser("search", help="search a saved index")
    search.add_argument("index", type=Path)
    search.add_argument("query")
    brief = commands.add_parser("brief", help="build a cited brief from a saved index")
    brief.add_argument("index", type=Path)
    brief.add_argument("query")
    batch = commands.add_parser("batch", help="build cited briefs for a JSON array of queries")
    batch.add_argument("index", type=Path)
    batch.add_argument("queries", type=Path)
    for retrieval in (search, brief, batch):
        retrieval.add_argument("--limit", type=int, default=5)
        retrieval.add_argument("--context-lines", type=int, default=0,
                               help="include up to three neighboring lines on each side")
    for report in (brief, batch):
        report.add_argument("--output", type=Path, help="save the result to a new file")

    args = parser.parse_args()
    try:
        if args.command == "build":
            result = build_index(args.index, args.sources)
        elif args.command == "refresh":
            result = refresh_index(args.index, args.sources)
        elif args.command == "sync":
            result = sync_index(args.index, args.sources)
        elif args.command == "inspect":
            result = inspect_index(args.index)
        elif args.command == "brief":
            result = build_index_brief(args.index, args.query,
                                       limit=args.limit, context_lines=args.context_lines)
        elif args.command == "batch":
            result = build_index_batch(args.index, json.loads(read_text(args.queries)),
                                       limit=args.limit, context_lines=args.context_lines)
        else:
            result = search_index(args.index, args.query, limit=args.limit, context_lines=args.context_lines)
        payload = json.dumps(result, ensure_ascii=False, indent=2) + "\n"
        if getattr(args, "output", None) is None:
            print(payload, end="")
        else:
            save_report(args.output, payload)
    except (OSError, ValueError, sqlite3.Error, RecursionError) as error:
        parser.error(str(error))


if __name__ == "__main__":
    main()
