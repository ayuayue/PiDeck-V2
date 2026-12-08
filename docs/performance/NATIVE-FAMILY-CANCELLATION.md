# Native WorkBuddy/CodeBuddy history cancellation

## Scope

Round 55 adds request-scoped cancellation to the shared JSONL reader used by WorkBuddy and CodeBuddy. The existing `Source.Read` entry remains a background wrapper; both sources now provide the optional `Source.ReadContext` entry used by the HTTP native transcript path. The shared implementation covers the metadata pre-scan and the full transcript scan, so cancellation does not return a partially parsed `Session`.

A single blocking file open or scanner read may still finish before the next context check. This round adds parser-boundary cancellation and preserves the existing conversion and source registration behavior; it does not claim forced interruption of filesystem I/O.

## Implementation

- `internal/sessionimport/codebuddy.go` registers `ReadContext` for the WorkBuddy and CodeBuddy `familySource` values.
- `readFamily` remains the `context.Background()` wrapper; `readFamilyContext` checks before opening, before and after each scanner record, and before/after the final flush and tool-result repair.
- `readFamilyCwdContext` applies the same checks to the metadata pre-scan. Non-cancellation metadata read errors retain the old best-effort behavior of the background reader.
- No protocol, schema, configuration, cache, or dependency changes were made.

## Verification

`internal/sessionimport/codebuddy_context_test.go` uses one valid shared-family JSONL fixture for both sources and verifies background/context equivalence, pre-cancellation, and mid-scan cancellation. A canceled read returns `context.Canceled` and an empty `Session` for both WorkBuddy and CodeBuddy.

Commands:

```powershell
go test ./internal/sessionimport -run '^TestFamilyReadContext' -count=1 -v -timeout=20s
go test ./internal/sessionimport -count=1 -timeout=40s
gofmt -w internal/sessionimport/codebuddy.go internal/sessionimport/codebuddy_context_test.go
git diff --check
```

The focused gate passed 6 tests in the affected package. The full `internal/sessionimport` package gate passed 49 tests.

## Limits

Only the shared WorkBuddy/CodeBuddy JSONL reader is context-aware in this round. Claude/Qoder, Kimi/MiniMax, Cursor, and SQLite-backed native sources retain their background `Read` behavior. One blocking filesystem or database operation is not forcibly interrupted. Native background loading, export, real UI or network load, TCP/TLS gates, race testing, same-time pressure, shared-cache parsing already in progress, and the four overall performance/reliability targets remain unverified.
