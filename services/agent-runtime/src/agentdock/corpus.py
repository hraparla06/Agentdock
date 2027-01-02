"""Build and search a persistent index of explicitly supplied local documents."""

import argparse
import json
import sqlite3
from contextlib import closing, contextmanager
from pathlib import Path
from tempfile import TemporaryDirectory

from .research import MAX_PASSAGE_CHARS, MAX_SOURCES, QUESTION_WORDS, WORDS, load_sources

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
        rows = (
            (str(source), number, line)
            for source, lines in documents.items()
            for number, line in enumerate(lines, 1)
            if line.strip()
        )
        count = connection.executemany(
            "INSERT INTO passages (source, line, text) VALUES (?, ?, ?)", rows,
        ).rowcount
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


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    build = commands.add_parser("build", help="index the supplied files, replacing any previous snapshot")
    build.add_argument("index", type=Path)
    build.add_argument("sources", nargs="+", type=Path)
    refresh = commands.add_parser("refresh", help="update selected sources in an existing index")
    refresh.add_argument("index", type=Path)
    refresh.add_argument("sources", nargs="+", type=Path)
    inspect = commands.add_parser("inspect", help="show the source inventory and passage counts")
    inspect.add_argument("index", type=Path)
    search = commands.add_parser("search", help="search a saved index")
    search.add_argument("index", type=Path)
    search.add_argument("query")
    search.add_argument("--limit", type=int, default=5)
    search.add_argument("--context-lines", type=int, default=0,
                        help="include up to three neighboring lines on each side")

    args = parser.parse_args()
    try:
        if args.command == "build":
            result = build_index(args.index, args.sources)
        elif args.command == "refresh":
            result = refresh_index(args.index, args.sources)
        elif args.command == "inspect":
            result = inspect_index(args.index)
        else:
            result = search_index(args.index, args.query, limit=args.limit, context_lines=args.context_lines)
    except (OSError, ValueError, sqlite3.Error) as error:
        parser.error(str(error))
    print(json.dumps(result, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
