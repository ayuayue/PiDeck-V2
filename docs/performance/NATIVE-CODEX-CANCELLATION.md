# Native Codex history cancellation

## Scope

Round 54 adds a context-aware reader contract for one representative native source: Codex JSONL. `sessionimport.Source.Read` remains the background API; sources that do not provide `ReadContext` keep their existing behavior. The HTTP session path now uses the context-aware workbench reader, while background native loading and export keep their background wrapper.

The Codex reader checks the request context before opening the file, before processing each scanned record, and before flushing the parsed session. A canceled read returns the canonical context error and an empty `Session`, so partially parsed messages are not published. A single blocking file open or scanner read may still finish before the next check; this round does not claim forced interruption of filesystem I/O.

## Implementation

- `internal/sessionimport/source.go` adds optional `ReadContext` to `Source`.
- `internal/sessionimport/codex.go` keeps `readCodex` as a `context.Background()` wrapper and adds `readCodexContext` for the Codex scanner loop.
- `internal/workbench/acp_native_history.go` adds `readNativeTranscriptContext`; it uses `ReadContext` when a source supplies it and falls back to `Read` otherwise.
- `internal/workbench/remote_snapshot.go` uses the context-aware reader only for the HTTP native transcript path.

## Verification

The isolated `internal/sessionimport/codex_context_test.go` fixture reuses the repository's valid Codex JSONL shape and verifies:

- context-aware parsing equals the existing background parse;
- an already canceled context returns `context.Canceled` and an empty session;
- cancellation during scanner-loop checks returns `context.Canceled` and does not return a partial session.

Commands:

```powershell
go test ./internal/sessionimport -run '^TestCodexReadContext' -count=1 -v -timeout=20s
go test ./internal/workbench -run '^Test(RemoteTranscript(RequestCancellation|NativePublicationCancellation)|RemoteStateRequestCancellation|TargetHistoryContextCancellation)$' -count=1 -v -timeout=40s
```

The Codex tests passed with 2 tests in the affected package. The workbench caller gate passed 21 tests. `gofmt` and `git diff --check` also passed.

## Limits

Only the Codex JSONL parser loop is context-aware in this round. Other native sources, including file readers and SQLite-backed readers, retain their background `Read` behavior; one blocking filesystem or database operation is not forcibly interrupted. Native background loading, export, real UI or network load, TCP/TLS gates, race testing, same-time pressure, and the four overall performance/reliability targets remain unverified.
