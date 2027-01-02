# Local model adapters

Run the offline contract tests from the repository root:

```sh
PYTHONPATH=services/agent-runtime/src python3 -B -m unittest discover -s services/agent-runtime/tests
```

The model gateway validates the requested result fields and rejects new
requests when all execution slots are occupied. Each call has a deadline.
The local adapters use curl on a numeric loopback address, disable proxies
and redirects, and stop the HTTP subprocess on cancellation. Use an
installed model name and a running Ollama or llama.cpp server. The
default origins are `http://127.0.0.1:11434` and `http://127.0.0.1:8081`,
respectively. The fixture path needs neither a server nor a download.

Set a finite queue limit to accept waiting requests. The request deadline
includes time spent in the queue. Gateway usage counters are local to the
process and track successes, failures, timeouts, cancellations, overload
rejections, and current queue depth.

Capture the PostgreSQL subprocess baseline on the isolated integration
stack with `AGENTDOCK_BENCH_DATABASE=1 make test-integration`. This runs
three 30-query samples against the same store used by the integration
suite. Each operation includes launching psql and opening a connection.
This measures the existing boundary before any pooled driver change.

## PostgreSQL subprocess baseline

The live integration run passed all 11 tests. On Linux ARM64 in Docker
Desktop, three samples of 30 sequential `SELECT 1` calls produced:

| Sample | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| 1 | 16,582,079 | 41,697 | 99 |
| 2 | 15,760,686 | 41,175 | 97 |
| 3 | 15,139,235 | 41,042 | 97 |

Median elapsed time was 15.76 ms per operation. This includes the psql
subprocess and connection setup. Allocation counts are for the Go process.
Use the same query and environment for the pooled driver comparison.

The six offline model tests pass. Live Ollama inference with `qwen3.5:4b`
returned and validated a structured result. llama.cpp has offline contract
coverage. Live llama.cpp inference remains unverified.

Gateway usage also totals provider-reported input and output tokens.
Missing or invalid counts are omitted. Fixture calls without counts stay
visible in the request totals.

The router lists explicitly configured capability labels and sends requests
to a named model. Missing capabilities and unavailable providers fail
without falling back to another model. Capability labels come from local
configuration.

## Search local documents and generate a research brief

Run from the repository root with Python 3.14. Supply UTF-8 text or
Markdown files explicitly. The command returns JSON with excerpts and
one-based line ranges.

```sh
PYTHONPATH=services/agent-runtime/src python3 -m agentdock.research \
  'worker lease recovery' docs/operations/worker-leases.md --context-lines 1
```

To generate a brief, append `--backend ollama --model YOUR_MODEL` or
`--backend llama.cpp --model YOUR_MODEL` with a running local server and
its configured model name. Citation IDs are resolved to the excerpts
sent to the model. Search alone requires no model server.

Add `--output brief.json` to save the result as JSON. Choose a new path.
AgentDock publishes the completed output in one step and rejects an existing
file, including any input document used for the search.

Use `--extractive` to generate a brief of verbatim findings without loading
an inference model. Each finding references an evidence entry by its one-based
position. Entries retain their source path and inclusive line range. Combine
with `--output` to save the brief. Choose either extractive mode or a model backend.

To check a saved report, supply its original source files explicitly:

```sh
PYTHONPATH=services/agent-runtime/src python3 -m agentdock.research \\
  --verify-report brief.json docs/operations/worker-leases.md
```

Verification compares each excerpt with its saved line range and reports an
error if that text changed or the source was omitted. For extractive briefs it
also checks that the findings match the cited excerpts.

Use `--batch` with a JSON array of up to 32 queries to generate extractive
briefs against the same source snapshot. Results follow the input query
order, and each brief has its own source citations. Add `--output` to save
the array to a new JSON file.

## Index documents for repeated searches

Use Python with SQLite FTS5 support. AgentDock stores excerpts and their
source line numbers in a local SQLite file, so queries can reuse the indexed
snapshot across processes.

```sh
export PYTHONPATH=services/agent-runtime/src
python3 -m agentdock.corpus build corpus.sqlite3 docs/operations/worker-leases.md
python3 -m agentdock.corpus search corpus.sqlite3 'lease recovery'
make test-python
```

Rebuilding replaces the searchable snapshot with the supplied documents.
The database contains source text, and SQLite may retain previously indexed
text in freed pages after a rebuild. Keep each index in a private location
with the same access restrictions as its source documents.

Pass a batch export to `--verify-report` with the original source paths to
verify every brief in order. The `verified` count is the total number of
matching evidence entries. A batch with no matches can verify with a count of zero.

### Generate briefs from an index

Use the saved index to generate extractive briefs with source paths and line
ranges. Batch queries share one read snapshot, so a concurrent refresh cannot
mix corpus versions within an export.

```sh
python3 -m agentdock.corpus brief corpus.sqlite3 'lease recovery' --output indexed-brief.json
printf '%s\n' '["lease recovery", "worker heartbeat"]' > queries.json
python3 -m agentdock.corpus batch corpus.sqlite3 queries.json --limit 3 --output indexed-batch.json
```

Batch input is a UTF-8 JSON array of up to 32 queries. Results follow input order,
including repeated queries. Add `--context-lines` to include surrounding lines.
Pass the exported JSON to `--verify-report` with the original source paths to
check citations against the source text.

### Refresh and evaluate a corpus

Run `python3 -m agentdock.corpus refresh INDEX SOURCE...` to replace passages
for selected files without rebuilding the rest of the index. A failed refresh
keeps the previous snapshot. The index limit applies to sources with passages.

Use `sync` when you have the complete list of documents that should be
searchable. It adds new sources, updates edited sources, and removes sources
omitted from the list in a single transaction.

```sh
python3 -m agentdock.corpus sync corpus.sqlite3 docs/operations/worker-leases.md docs/operations/execution-recovery.md
```

Run `python3 -m agentdock.retrieval_eval INDEX CASES.json --limit 5` to measure
recall and mean reciprocal rank against expected source lines. Cases are a
JSON array of objects with `query`, `source`, and one-based `line` fields.
Relative source paths resolve from the cases file. Each evaluation uses one
committed snapshot even when the index is refreshed concurrently.

To check a refreshed index against a saved baseline, run the same cases
against both indexes. The report shows recall and mean reciprocal rank
deltas and lists the cases whose ranks changed.

```sh
python3 -m agentdock.retrieval_eval candidate.sqlite3 cases.json --against-index baseline.sqlite3 --fail-on-regression
```

The command exits with status 1 if any expected result moves down or drops
out of the result set. The JSON report is still emitted for diagnosis.

### Export batch reports as JSON Lines

Add `--format jsonl` to `--batch` for one query result per line. Pass the
same format flag to `--verify-report` to check the saved citations.
JSON arrays remain the default batch format.
