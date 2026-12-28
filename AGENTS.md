# Backend Coding Rules

Non-negotiable conventions. Follow strictly.

## Required Skill Check

- Before making changes or reviewing code, check the repository's `.agents/` directory for applicable skills.
- Backend work in this repository requires reading `.agents/skills/vibes-backend/SKILL.md` in full before acting.
- Treat the skill and this `AGENTS.md` as cumulative, mandatory guidance. If additional applicable skills are added under `.agents/`, read those in full as well.

## Critical Rules

- **No service/repository patterns** - no `service.*` or `repository.*` layers
- **No `New*` constructors** - prefer struct literals
- **No generic slice returns for workers** - worker methods must return single items or nil
- **Atomic DB Operations** - prefer single-action DB methods over list+loop in handlers
- **Control Flow Errors** - use `internalerror.ErrExpected{Err: internalerror.ErrNonRecoverable{...}}` for no-op
- **NO Error Constructors** - always use struct literals for errors
- **No inline error assignment** - never `if err := ...; err != nil {}`
- **Never return `nil, nil`** from `(*T, error)` functions
- **All errors wrapped** with context: `fmt.Errorf("error doing X: %w", err)`
- **All HTTP in clients** - packages under `client/`, consumed via interfaces
- **Domain types in `vibe/`** - ALL business logic types in separate files
- **Don't touch `monitoring/`**
- **Limit Return Values** - NEVER return more than 2 values. 3 or more is strictly illegal.
- **Strict Typing**: Use strong typing everywhere. Avoid `interface{}`/`any` unless absolutely necessary (e.g. strict reflection).
- **No `any` type**: Use explicit types, compose when needed.
- **Error Handling**: Return errors, don't panic. Use custom error types for specific failure modes.
- **NO Inlined Structs** - never use `struct{}{}` or anonymous structs.
- **NO Hardcoded JSON Slices** - never use `[]byte("{}")` or similar hacks.
- **Separate Const Declarations** - Do not group constants in a block (e.g. `const (...)`). Declare each on its own line: `const X = "x"`.

## File Layout

- `cmd/server` starts the process. Load environment settings in `config.Config`.
- `server/server.go` constructs clients and manages their lifetime. Register HTTP routes in `server/router.go` and scheduled events in `server/internal/event/event.go`.
- `server/internal/middleware` establishes the request context and enforces authentication. Keep HTTP and scheduled handlers in `server/internal/handler` grouped by feature and API version.
- `vibe/` holds domain types, shared payloads and narrow interfaces.
- `client/database/database.go` contains the PostgreSQL client and initialization. Keep operations, prepared statements and row mapping together in the matching feature file.
- `client/redis` handles caches, events, rate limits and short-lived coordination.
- External integrations live under `client/`, including `youtube`, `soundcloud`, `gemini`, `jev`, `plausible` and `zoff`.

## Handler Pattern

HTTP handlers return `http.HandlerFunc`. Inject each dependency once through the narrowest matching domain interface. Keep the control flow, event construction, marshaling and response writes inline. See `GetRoomV2` in [roomv2.go](server/internal/handler/roomv2.go).

Use `mux.Vars(r)` for path parameters. Format every `handleError` call with one argument per line and return immediately.

```go
room, err := db.GetRoomV2(ctx, roomID, session.UserID)
if err != nil {
    handleError(
        w,
        fmt.Errorf("error fetching room: %w", err),
        http.StatusInternalServerError,
        true,
    )
    return
}
```

Set `Content-Type` before writing JSON. Check write errors. Once the response has started, stop on failure without attempting another response.

## Data ownership

- PostgreSQL is the source of truth for sessions, room membership, listener clients and devices, permissions, queues, playback and all other application state. Persist changes in PostgreSQL before broadcasting them. Add reversible schema changes in `zoff-music/vibes-migrator` and deploy them before dependent backend changes.
- Use Redis for expiring caches of data recoverable from PostgreSQL or an upstream provider, inter-pod events, bounded replay history, rate limits and short-lived coordination leases. Never use a Redis key as the only record of application state, even with a TTL or to avoid a database query.
- Design for cache eviction and replay gaps. Rebuild from the authoritative source or request fresh provider verification. A missing cache entry must never grant access or lose committed data. Test cold-cache behavior and keep session data out of event payloads.

## Database Pattern

Every query must be a single atomic prepared statement. Do not manage transactions in Go. Follow the one-to-one naming used by `ResolveRoom` in [rooms.go](client/database/rooms.go).

- `prepareXStmt()` prepares `XStatement`. Register it during initialization and close it during shutdown.
- `X()` executes `XStatement` using `QueryRowContext`, `QueryContext` or `ExecContext`. Always use the local five-second timeout shown below.
- Use PostgreSQL parameters such as `$1`, sequential table aliases beginning with `a`, and CTE names ending in `_q`. Avoid shadowing outer aliases in correlated subqueries.
- Guard multi-pod worker claims against concurrent processing, for example with `FOR UPDATE SKIP LOCKED`.
- Handle empty lookups with a non-nil empty result and `IsEmpty()`. For a worker with no work, use the expected non-recoverable error from the critical rules.

```go
func (c *Client) ResolveRoom(ctx context.Context, lookup vibe.RoomNameLookup) (*vibe.RoomResolution, error) {
    span, ctx := tracing.StartSpanFromContext(ctx, "ResolveRoom")
    defer span.End()
    cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
    defer cancel()

    row := c.ResolveRoomStatement.QueryRowContext(cctx, lookup.Name, lookup.EncodedID, lookup.LegacyID)
    var resolution vibe.RoomResolution
    err := row.Scan(&resolution.ID)
    if err != nil {
        if errors.Is(err, sql.ErrNoRows) {
            return &vibe.RoomResolution{}, nil
        }
        return nil, fmt.Errorf("error resolving room: %w", err)
    }
    return &resolution, nil
}
```

## Session Management

Use the verified session provided by middleware. Require a valid identity for protected actions.

```go
session, ok := helper.GetSessionFromContext(ctx)
if !ok || session.IsEmpty() {
    handleError(
        w,
        fmt.Errorf("error unauthorized: missing session"),
        http.StatusUnauthorized,
        false,
    )
    return
}
```

Keep room privileges separate from dashboard permissions. Check current permissions in PostgreSQL through the appropriate middleware and client interfaces. Never authorize from a display name, client label, device estimate or cached response.

## Room Modes

### Server Mode (`vibe.RoomModeServer = "server"`)
- Server controls playback automatically
- Auto-plays first song when added to empty queue
- Continues to next song when current ends
- Skip settings apply to all users

### Host Mode (`vibe.RoomModeHost = "host"`)
- Only the host can control playback (play/pause/seek/skip)
- Other users can only add songs and vote
- Host is determined by `room.HostID`
- Democratic skip voting disabled (host decides)

## Skip Logic Implementation

Check skip permissions and host mode before deciding whether to vote or advance playback. Use the room's `SkipAllowed` and `DemocraticSkip` settings and the verified host and admin status. See `SkipPlaylistItem` in [skip.go](client/database/skip.go) and `RequiresSkipVote` in [skipv2.go](vibe/skipv2.go).

## SSE Event Broadcasting

Build the events inline. Use the versioned batch notifier for multiple updates. Do not create broadcast helpers. For V3, pass a slice of `vibe.RoomEventV3` to `notifier.NotifyRoomUpdatesV3`. Preserve event origins so remote controllers avoid self-echo and remain separate from listeners. Check the notification error.

## OAuth Flow Implementation

Keep `Authorize`, `OAuthCallback` and `GetToken` in [authorization.go](server/internal/handler/authorization.go). Bind expiring state to the initiating browser session and provider in PostgreSQL. Validate and consume it once before exchanging a code through the provider client. Persist the resulting authorization in PostgreSQL. Keep credentials out of logs and error responses.

## Tracing

Required for all methods taking `context.Context` **except HTTP handlers**
(middleware handles those), process-lifetime listener/subscription loops, and
scheduled event `Handle` methods (the `AppEvent` dispatcher traces each bounded
handler invocation):

```go
span, ctx := tracing.StartSpanFromContext(ctx, "MethodName")
defer span.End()
```

Do not wrap an unbounded listener loop in a span. A span must describe bounded
work and finish in a useful timeframe. Long-running methods such as
`SubscribeAndListen` must keep the incoming context unchanged and create a new
span for each bounded event or scheduled task handled inside the loop.

Never add spans to event subscription or replay code, including its setup
steps: `Subscribe`, `SubscribeFrom`, replay preparation and reading, and the
SSE handlers that hold them. These paths keep their context open for the life
of a client connection, often 30 minutes or more, so any span there becomes a
trace that long and pollutes Tempo. Leave them untraced even when a sub-step
looks bounded.

Do not start another span inside a scheduled event `Handle` implementation.
`AppEvent.SubscribeAndListen` creates the invocation span immediately around
the `Handler.Handle` call, so a handler-level span only duplicates that trace.

## Error Wrapping

All errors must be wrapped. Error messages start with "error ".

```go
// Good
return nil, fmt.Errorf("error fetching room: %w", err)

// Bad - no wrapping
return nil, err

// Bad - inline assignment
if err := doThing(); err != nil { }
```

## Interface Naming

- Action verbs: `Fetcher`, `Creator`, `Updater`, `Deleter`
- Combined interfaces: `RoomGetterUpdater`, `PlaybackFetcher`
- PubSub interfaces end with `Notifier`
- PubSub methods start with `Notify`
- Avoid name stuttering: in `vibe` package, use `Room` not `VibeRoom`

## API Conventions

- Endpoints plural: `/rooms`, `/songs`
- Proper REST verbs
- DELETE has no body
- Versioned routes: `/api/v1`
- All handlers use `handleError()`
- Path parameters via gorilla/mux: `{id}`, `{songId}`
- Query parameters for search: `?q=query`

## Common Interface Patterns

Compose capabilities in `vibe/` and inject only the methods the handler uses. A worker processes one claimed unit per call.

```go
type RoomV2Fetcher interface {
    GetRoomV2(ctx context.Context, roomID string, userID string) (*RoomV2, error)
}

type RoomV2SettingsUpdater interface {
    RoomV2Fetcher
    UpdateRoomV2(ctx context.Context, room *RoomV2) (*RoomV2, error)
    SessionProfileFetcherCreator
}

type ExpiredPlaybackPlaylistItemFetcher interface {
    PlaylistItemPositionFetcher
    ProcessNextExpiredPlaybackV2(ctx context.Context) (*PlaybackAdvanceV2, error)
}
```

## Tests

Use a named case type, a `tests := []testCase{...}` table and a `for _, tt := range tests` loop with `t.Run(tt.name, ...)` for all tests, including single-case smoke tests. Run focused tests and the relevant Makefile targets. Exercise database changes against PostgreSQL with the matching migrations.

## Environment Variables

Read [config.go](config/config.go) for the complete list and defaults. Pass settings through `config.Config`. Existing environment values take precedence over optional `.env` files. Missing files are allowed. Invalid or unreadable files fail startup without logging their contents.

- Configure `DATABASE_URL`, `REDIS_URL` and a random `COOKIE_SECRET` of at least 32 bytes.
- Provider initialization requires `YOUTUBE_API_KEY`, `GEMINI_API_KEY` and `JEV_API_KEY`.
- Set `ADMIN_PASSWORD_PEPPER` to enable the admin API. Set `CAST_TOKEN_SECRET` to at least 32 random bytes when enabling Cast tokens.
- OAuth settings include `SOUNDCLOUD_CLIENT_ID`, `SOUNDCLOUD_CLIENT_SECRET`, `YOUTUBE_CLIENT_ID`, `YOUTUBE_CLIENT_SECRET` and the corresponding redirect URIs.
- Runtime settings include `PORT`, `INTERNAL_PORT`, `CORS_ALLOWED_ORIGINS` and `DEBUG`.
