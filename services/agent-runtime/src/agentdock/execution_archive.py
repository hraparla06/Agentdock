"""Archive AgentDock execution events in SQLite and export scoped JSON Lines pages."""

import argparse
import json
import os
import sqlite3
import sys
from collections.abc import Iterator
from contextlib import closing
from pathlib import Path

from .execution_timeline import (
    MAX_CAPTURE_BYTES,
    MAX_CAPTURE_LINES,
    MAX_EVENT_BYTES,
    _decode_event,
    _label,
    _uuid,
)

_DEFAULT_LIMIT = 1000
_MAX_SEQUENCE = (1 << 63) - 1
_APPLICATION_ID = 0x41444556
_SCHEMA_VERSION = 1
_SCHEMA = """
    CREATE TABLE execution_events (
        event_id TEXT PRIMARY KEY NOT NULL,
        tenant_id BLOB NOT NULL,
        run_id TEXT NOT NULL,
        sequence INTEGER NOT NULL CHECK(sequence > 0),
        envelope BLOB NOT NULL,
        UNIQUE (tenant_id, run_id, sequence)
    )
"""


def _connect(path: Path, *, readonly: bool) -> sqlite3.Connection:
    if not readonly:
        try:
            descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        except FileExistsError:
            pass
        else:
            os.close(descriptor)
    mode = "ro" if readonly else "rw"
    return sqlite3.connect(f"{path.resolve().as_uri()}?mode={mode}", uri=True)


def _check_schema(connection: sqlite3.Connection, *, initialize: bool = False) -> None:
    application_id = connection.execute("PRAGMA application_id").fetchone()[0]
    version = connection.execute("PRAGMA user_version").fetchone()[0]
    if (application_id, version) == (_APPLICATION_ID, _SCHEMA_VERSION):
        return
    if initialize and (application_id, version) == (0, 0):
        existing = connection.execute("SELECT 1 FROM sqlite_master LIMIT 1").fetchone()
        if existing is None:
            connection.execute(_SCHEMA)
            connection.execute(f"PRAGMA application_id = {_APPLICATION_ID}")
            connection.execute(f"PRAGMA user_version = {_SCHEMA_VERSION}")
            return
    raise ValueError("not a supported execution archive")


def _capture_records(path: Path) -> Iterator[tuple[int, bytes, dict, str]]:
    total_bytes = 0
    with path.open("rb") as stream:
        records = iter(lambda: stream.readline(MAX_EVENT_BYTES + 3), b"")
        for number, raw in enumerate(records, 1):
            total_bytes += len(raw)
            if total_bytes > MAX_CAPTURE_BYTES or number > MAX_CAPTURE_LINES:
                raise ValueError(f"line {number}: capture exceeds its size or event count limit")
            raw = raw.removesuffix(b"\n").removesuffix(b"\r")
            if len(raw) > MAX_EVENT_BYTES:
                raise ValueError(f"line {number}: event exceeds {MAX_EVENT_BYTES} bytes")
            try:
                event, canonical = _decode_event(raw)
            except (ValueError, RecursionError) as error:
                raise ValueError(f"line {number}: {error}") from error
            yield number, raw, event, canonical


def _tenant_key(tenant: str) -> bytes:
    # SQLite TEXT binding rejects unpaired surrogates accepted by the capture decoder.
    return tenant.encode("utf-8", errors="surrogatepass")


def import_capture(archive: Path, capture: Path) -> dict[str, int]:
    """Import every line in a transaction or leave the archive's rows unchanged."""
    if archive.exists() and archive.samefile(capture):
        raise ValueError("archive and capture must be different files")
    inserted = duplicates = 0
    with closing(_connect(archive, readonly=False)) as connection, connection:
        connection.execute("BEGIN IMMEDIATE")
        _check_schema(connection, initialize=True)
        for number, raw, event, canonical in _capture_records(capture):
            event_id = event["event_id"].lower()
            existing = connection.execute(
                "SELECT envelope FROM execution_events WHERE event_id = ?", (event_id,),
            ).fetchone()
            if existing is not None:
                _, previous = _decode_event(existing[0])
                if previous != canonical:
                    raise ValueError(f"line {number}: conflicting event ID")
                duplicates += 1
                continue
            cursor = connection.execute(
                """
                INSERT INTO execution_events (event_id, tenant_id, run_id, sequence, envelope)
                VALUES (?, ?, ?, ?, ?)
                ON CONFLICT (tenant_id, run_id, sequence) DO NOTHING
                """,
                (event_id, _tenant_key(event["tenant_id"]), event["run_id"].lower(), event["sequence"], raw),
            )
            if not cursor.rowcount:
                raise ValueError(f"line {number}: conflicting sequence for tenant and run")
            inserted += 1
    return {"inserted": inserted, "duplicates": duplicates}


def export_events(
    archive: Path,
    *,
    tenant: str,
    run_id: str,
    after_sequence: int = 0,
    limit: int = _DEFAULT_LIMIT,
) -> Iterator[bytes]:
    """Yield one bounded page of newline-terminated envelopes in ascending sequence order."""
    if not _label(tenant):
        raise ValueError("tenant must be between 1 and 128 characters")
    if not _uuid(run_id):
        raise ValueError("invalid run ID")
    if type(after_sequence) is not int or not 0 <= after_sequence <= _MAX_SEQUENCE:
        raise ValueError("after-sequence must be a nonnegative signed 64-bit integer")
    if type(limit) is not int or not 1 <= limit <= MAX_CAPTURE_LINES:
        raise ValueError(f"limit must be between 1 and {MAX_CAPTURE_LINES}")

    with closing(_connect(archive, readonly=True)) as connection:
        _check_schema(connection)
        rows = connection.execute(
            """
            SELECT envelope FROM execution_events
            WHERE tenant_id = ? AND run_id = ? AND sequence > ?
            ORDER BY sequence
            LIMIT ?
            """,
            (_tenant_key(tenant), run_id.lower(), after_sequence, limit),
        )
        total_bytes = 0
        for (envelope,) in rows:
            total_bytes += len(envelope) + 1
            if total_bytes > MAX_CAPTURE_BYTES:
                break
            yield envelope + b"\n"


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)

    ingest = commands.add_parser("import", help="atomically add a JSON Lines capture")
    ingest.add_argument("archive", type=Path)
    ingest.add_argument("capture", type=Path)

    export = commands.add_parser("export", help="write a tenant and run's sorted JSON Lines page")
    export.add_argument("archive", type=Path)
    export.add_argument("--tenant", required=True, help="tenant ID")
    export.add_argument("--run-id", required=True, help="run UUID")
    export.add_argument("--after-sequence", type=int, default=0, help="exclusive sequence cursor")
    export.add_argument("--limit", type=int, default=_DEFAULT_LIMIT, help="maximum events per page")
    args = parser.parse_args()

    try:
        if args.command == "import":
            print(json.dumps(import_capture(args.archive, args.capture), indent=2))
        else:
            for line in export_events(
                args.archive, tenant=args.tenant, run_id=args.run_id,
                after_sequence=args.after_sequence, limit=args.limit,
            ):
                sys.stdout.buffer.write(line)
    except (OSError, sqlite3.Error, ValueError) as error:
        parser.error(str(error))


if __name__ == "__main__":
    main()
