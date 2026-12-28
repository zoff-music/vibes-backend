---
name: vibes-backend
description: Build, refactor, review, or debug the Vibes Go backend, including HTTP APIs, app events, domain interfaces, PostgreSQL clients, provider integrations, monitoring, tests, and server wiring.
---

# Vibes Backend

Use these rules for Go backend work in this repository.

## Workflow

1. Identify whether the change is API routing, app-event processing, a client, domain code, or tests.
2. Read nearby code first and match the existing shape before introducing new patterns.
3. Keep handlers as readable business recipes. Put dependency-specific implementation in clients.
4. Put shared data types and minimal interfaces in the `vibe` domain package.
5. Keep the existing `monitoring/` package wired through the backend. New tracing, metrics, or middleware work should follow the current monitoring package shape.
6. Do not use global variables or generics unless explicitly requested.
7. Run focused Go tests and the relevant Makefile target before finishing.
8. Write Go tests and smoketests as table tests. Even single-scenario tests must use a named case type, a `tests := []testCase{...}` table and a `for _, tt := range tests { t.Run(tt.name, ...) }` loop so new cases can be added without changing the test shape.

## Project Layout

- `cmd/server`: backend server entrypoint.
- `config`: env and `.env` backed configuration.
- `vibe`: shared domain structs, request/response payloads, and minimal interfaces.
- `server`: server setup, dependency injection, and top-level router.
- `server/internal/handler`: HTTP and scheduled app-event handlers.
- `server/internal/event`: app-event dispatcher and wiring.
- `client/database`: Postgres client split by mirrored feature files.
- `client/redis`: expiring caches, rate limits, short-lived leases, inter-pod events and bounded replay. Keep sessions, listener connections and all other application state in PostgreSQL. Cache eviction must preserve committed state and permissions.
- `client/youtube` and `client/soundcloud`: external music provider clients.
- Database migrations live in the separate `zoff-music/vibes-migrator` repository.

## Public Repository References

- Keep documentation and skill guidance portable: identify related repositories by their GitHub owner/name, never by a contributor's local filesystem path.
- Do not mention private repositories, private deployment configuration, or private checkout layouts in this public repository.

## Architecture

- `server.go` owns dependency injection and concrete client construction.
- `server/internal/event/event.go` may wire app-event handlers with concrete clients.
- Other packages should depend on domain interfaces, not concrete clients.
- The only packages allowed to import `client/...` are `server.go`, `server/internal/event/event.go`, and client package tests for their own package.
- Clients must not call other clients.
- Handlers must not declare reusable interfaces; shared interfaces belong in `vibe`.
- Handler request/response structs that cross package or API boundaries belong in `vibe`.
- Routes are defined in `router.go`.
- App events are defined in `server/internal/event/event.go`.
- During process shutdown, cancel HTTP request and background-event contexts, drain the HTTP servers, and wait for those goroutines to exit before closing database, Redis, or provider clients. Do not hide shutdown races by merely suppressing closed-client errors.

## Go Style

- Always write `err := thing()` and handle `if err != nil` on the following lines.
- Wrap errors with context. Prefer messages shaped like `error [thing] in [function]: %w`.
- Use early returns. Do not add unnecessary `else`.
- Use slices, not fixed-length arrays.
- Avoid name stutter.
- Use minimal capability interfaces such as `Fetcher`, `Creator`, `Updater`, `Deleter`, and `Notifier`; combine names when combining interfaces.
- Do not use broad interface names such as `Manager`, `Service`, `Repository`, or `Coordinator`.
- Return at most two values.
- Return either `error` or `(*StructData, error)` for functions that return actual struct data. On error, return `nil, error`; on success, return `&StructData{}, nil` or `&data, nil`.
- If empty struct data is meaningful, return a struct pointer and give the struct an `IsEmpty` method instead of returning the struct by value.
- Scalar data such as `string`, `bool`, `int`, `int64`, and slices/maps can still be returned normally with `error`.
- Only Go test files may use underscores in filenames. Non-test Go files should use plain domain names such as `song.go`; avoid hyperspecific names like `song_skip.go`, `song_next.go`, or `song_playback.go`.
- Consolidate related operations and scheduled handlers into the existing feature file. Use `admin.go` for administration and its users/reviews, `listener.go` for listener usage, `playback.go` for playback reviews, and `playlist.go` for playlist imports. Do not create compound feature filenames such as `adminreview.go` or `playlistimport.go`.
- Keep client methods in the corresponding handler feature file, including their prepared statements, row types, scans, and mapping methods. Keep genuine API-version boundaries such as `roomv2.go` separate; do not create both `roomv2.go` and `roomsv2.go` for the same version.
- Do not use `any` or `interface{}`. Prefer explicit concrete types, even when it is more verbose.
- Never build JSON payloads with string formatting; define structs and use `json.Marshal`.
- Do not directly return another method call. Assign to a local variable first, then return it so error handling and wrapping can stay explicit.

## Database

- Postgres uses `database/sql` with the `pgx` driver and prepared statements.
- All database SQL should use prepared statements.
- Postgres placeholders should use `$1`, `$2`, and so on.
- Table and derived-table aliases must use sequential letters (`a`, `b`, `c`, `d`, `e`, and so on), not name abbreviations. Keep correlated subquery aliases distinct from their outer query aliases.
- Every common table expression (CTE) name must end in `_q`.
- Prefer one atomic SQL statement over Go-managed transactions.
- App-event worker claim queries that can be processed by multiple backend pods must use concurrency guards such as `FOR UPDATE SKIP LOCKED`.
- Do not add foreign keys unless explicitly requested.
- `client/database/database.go` contains the `Client` struct and `Init`.
- Feature files mirror the handlers/events using them, such as `session.go` and `events.go`.
- Keep database client files grouped by statement flow: prepare statement, method using it, row struct, row scan/rows scan, row map helpers, then next statement.
- Execute prepared statements only with context-aware methods, such as `QueryContext`, `QueryRowContext`, and `ExecContext`.
- Every database execution must use a local timeout context shaped exactly as `cctx, cancel := context.WithTimeout(ctx, 5*time.Second)` followed by `defer cancel()`.

## API

- Handler names and route names should match.
- Use plural nouns for route handlers.
- Handlers accept only the minimal interfaces they need.
- Pass each concrete dependency to a handler at most once. When one client provides multiple capabilities used by that handler, define one narrow domain interface containing exactly those methods and inject the client once.
- Keep each HTTP handler's control flow explicit in its exported handler function. Do not create handler receiver structs with shared `handle` methods, dispatch behavior through boolean mode arguments, call one handler from another, or return calls such as `h.handle(true)`.
- Prefer separate, verbose handler implementations when API versions or routes behave differently. Keep versioned handlers in matching files such as `events.go` and `eventsv2.go` so their flows can be reviewed independently.
- Do not extract handler business steps, event construction, serialization, response writing, SSE framing, or cursor writing into helper functions merely to reduce duplication. Keep those steps inline in each HTTP or scheduled handler so the full flow is visible, even when the result is deliberately verbose across handlers or API versions.
- Handler helper functions are allowed only for a genuinely reusable, dependency-free domain transformation that is not part of the handler's control flow. Do not use helpers as abbreviated handler fragments, output writers, or version switches.
- Config values must come from `config.Config` and be passed through client init or handler params.
- Set `Content-Type: application/json` for JSON responses.
- Use the existing error helper for HTTP errors.
- Always format `handleError` calls across multiple lines, with one argument per line.
- Treat HTTP and SSE contracts as multi-client APIs. The frontend repository serves platform web, mobile, remote, Cast, Android TV, and Samsung Tizen clients through `@vibes/api` and `@vibes/models`.
- When a contract changes, identify the matching frontend schema/request hook and coordinate the frontend update instead of adding client-specific backend behavior.
- Keep remote-control playback and room updates origin-aware so controllers do not become listeners or echo their own state changes.

## Tracing

- Trace bounded methods that accept `context.Context` unless their caller already provides the operation span.
- Do not wrap process-lifetime listener or subscription loops in a span. Keep the incoming context unchanged and create a span for each bounded event or scheduled task inside the loop.
- Never add spans to event subscription or replay code, including setup steps that look bounded: `Subscribe`, `SubscribeFrom`, replay preparation and reading, and the SSE handlers that hold them. Their contexts live as long as a client connection (often 30 minutes or more), so any span there becomes a trace that long and pollutes Tempo.
- Do not start a span inside scheduled event `Handle` implementations. `AppEvent.SubscribeAndListen` creates the invocation span immediately around `Handler.Handle`, so another handler-level span duplicates the same operation.
- HTTP handlers do not start spans because tracing middleware handles them.
