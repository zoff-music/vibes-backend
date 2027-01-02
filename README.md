# Vibes Backend

The Go backend for [Zoff](https://zoff.me) coordinates shared music queues
and watch parties. Participants join without an account. Each room has its
own settings and optional administrator password.

## Architecture Overview

[![Zoff application architecture](docs/architecture.svg)](docs/ARCHITECTURE.md)

See the [full architecture](docs/ARCHITECTURE.md) for application boundaries,
storage, permissions, event delivery, and deployment lifecycle. The
[application flow diagrams](docs/FLOWS.md) walk through joining rooms, chat,
playlist imports, generation, playback, remote control, agent access and page
measurements.

## Features

- MUSIC rooms with YouTube and SoundCloud, and YouTube-only WATCH rooms.
- Shared playlist items, voting, playlist imports, and
  synchronized playback through official provider players.
- Server-controlled playback or host-controlled rooms, administrator-only
  adding/skipping, democratic skip votes, and public-room browsing.
- Room chat and activity for additions, votes, removals, skips, and name changes.
- Versioned REST endpoints and replayable SSE, including incremental v3 playlist-item
  updates instead of repeatedly sending the full playlist.
- Paired remote controls, room-scoped Cast tokens, and shared contracts for web,
  mobile, television, Cast, and embed clients.
- Prompt-based playlist generation with Gemini and room-name moderation with JEV,
  provider metadata refresh, and bounded background retries.
- Protected global administration, usage counters, rate limiting, metrics, and
  OpenTelemetry tracing.

The [frontend](https://github.com/zoff-music/vibes-frontend) owns user interfaces.
The [migrator](https://github.com/zoff-music/vibes-migrator) owns PostgreSQL schema
changes. This service coordinates state; it does not host or extract media streams.

## AI agents

Connect an MCP client to `https://zoff.me/api/v1/mcp` over Streamable HTTP.
Browse public rooms or look up an existing room by name or ID. For changes,
[generate a key](https://zoff.me/settings/agents) in your Zoff browser and
save it in your client's secret settings. The agent shares that browser's
room permissions and votes.

MCP has no media search. Find music on the Zoff platform, YouTube, SoundCloud
or elsewhere, then add a track or playlist by link or ID. Zoff verifies the
metadata. See the [tool guide](docs/MCP.md) for setup, queue and playback examples.

## Getting Started

### Prerequisites

- Go matching [go.mod](go.mod), currently 1.27.5 or newer.
- PostgreSQL with the migrator's schema applied before starting the backend.
- Redis, required for event delivery, replay and caches even when rate
  limiting is disabled.
- Credentials for the music and playlist-generation providers you enable.

### Development

Configure a local `.env` or export environment variables:

```bash
export DATABASE_URL='postgres://user:password@localhost:5432/vibes?sslmode=disable'
export REDIS_URL='redis://localhost:6379/0'
export COOKIE_SECRET='replace-with-a-long-random-local-secret'
export YOUTUBE_API_KEY='your-youtube-api-key'
# Supply provider credentials securely through your runtime environment.
# GEMINI_API_KEY is required for generation; JEV_API_KEY for moderation.

make dev
```

Use deployment-specific random secrets. `COOKIE_SECRET` is required and must
contain at least 32 bytes; the old development default is rejected. A configured
`CAST_TOKEN_SECRET` must also contain at least 32 bytes. Review
[config/config.go](config/config.go) for the complete configuration and validation
rules.

### Environment Configuration

| Setting | Purpose |
| --- | --- |
| `DATABASE_URL`, `REDIS_URL` | Required storage connections |
| `PORT`, `INTERNAL_PORT` | Public API and internal health/metrics listeners; defaults 8080 and 8081 |
| `COOKIE_SECRET`, `ADMIN_PASSWORD_PEPPER`, `CAST_TOKEN_SECRET` | Session signing, global-admin password protection, and Cast token signing |
| `REQUEST_BODY_MAX_BYTES` | API request body limit, including chunked bodies; defaults to 1 MiB |
| `YOUTUBE_API_KEY` | Enables YouTube; OAuth client settings are separate |
| `SOUNDCLOUD_CLIENT_ID`, `SOUNDCLOUD_CLIENT_SECRET` | SoundCloud provider credentials |
| `PLAYLIST_GENERATION_MODEL` | Unprefixed Gemini model name; default `gemini-3.8-flash` |
| `MODERATION_MODEL` | Unprefixed JEV model name; default `jev-latest` |
| `GEMINI_API_KEY`, `JEV_API_KEY` | Credentials for generation and moderation respectively |
| `JEV_MODERATION_THRESHOLD` | Moderation probability threshold as a percentage; default `90`, valid range greater than 0 through 100 |
| `RATE_LIMIT_ENABLED` | Enables general route-policy rate limiting; defaults to false. Admin sign-in is always rate-limited, including internal requests |
| `ROOM_EVENT_REPLAY_MAX_EVENTS`, `ROOM_EVENT_REPLAY_MAX_AGE` | Replay bounds; defaults 100 events and 15m. Older cursors receive a fresh snapshot. |
| `CORS_ALLOWED_ORIGINS` | Allowed browser origins |
| `PLAUSIBLE_ENDPOINT`, `PLAUSIBLE_DOMAIN` | HTTPS collector URL and site domain accepted by the first-party analytics proxy |
| `OTEL_*` | Telemetry endpoint, service identity, sampling, and export timing |

### Analytics

`POST /api/v1/activities` forwards the visitor IP and user agent to Plausible
without forwarding application credentials. The proxy preserves explicit
`surface` values. For older browser tracker payloads with a script version
and no surface, it labels admin routes as `admin` and other pages as `web`.
An unversioned event without a surface stays unattributed because several
clients use the same room URL. This only affects newly ingested events.

Plausible can return HTTP 202 for filtered events. Check the response for
`X-Plausible-Dropped: 1` or inspect `plausible.dropped` and
`plausible.has_surface` on the `CreateAnalyticsEvent` span. The proxy forwards
both `i` and `interactive` when specified so Plausible CE 3.2.1 honors
non-interactive `Playback` events.

### Page measurements

Deploy migration 0049 from `zoff-music/vibes-migrator` before this backend,
then deploy Platform and Admin from `zoff-music/vibes-frontend`. Reverse that
order on rollback. `POST /api/v1/measurements` is a rate-limited, cookie-free
collector for fixed public page labels. Snapshots from the same view update
monotonically. Browser observations are untrusted and must never determine
permissions, billing or authoritative room counts. Every five minutes each pod removes
at most 5,000 observations older than 60 days. The time index and row locks
let concurrent workers drain an overdue backlog in small batches.

`GET /api/v1/admin/measurements` requires a verified admin and exposes only
aggregate counts. `days` accepts 1, 7 or 28. `offset` is the number of days
since the last included Oslo date. The default of 1 excludes today. Optional
filters are `entry`, `source` and `device`. Visits crossing midnight belong
to the day of their first observation. The placement mask uses the append-only
ordering in the frontend measurement schema. Slot 5 is the Start room button.

The Start room test accepts two extra setup labels, `start-v1-control` and
`start-v1-shortcut`, for the first measured setup visit per browser since
enrollment began. The browser marks that visit locally. Each of these variant
rows is a subset of the corresponding all-visit `control` or `shortcut` row.
Never add them together. Historical visits remain in the all-visit report.
The collector receives neither a persistent browser ID nor the group cookie.
Deploy support for these labels before enabling them in the web tracker.

### Checks and Builds

```bash
make test          # Swagger generation and race-enabled package compilation
make security      # gosec and govulncheck; also required before make build
GOFLAGS=-mod=mod go vet ./...
make build
make docs          # Regenerate Swagger from handler/domain declarations
make docker        # Build the production image
```

The production Docker target uses a
statically linked Go binary in a scratch image.

The production workflow requires both security scanners to pass before building
or publishing the image. Documentation generation remains a separate `docs`
target and CI step; `make build` generates docs, runs security, then compiles.
On a fresh checkout, run `make docs` before standalone scanner checks.
`GOSEC_VERSION` pins the current upstream commit while
`GOVULNCHECK_VERSION` defaults to the latest release. Both can be overridden when
running Make; scanner binaries are resolved by Go rather than taken from `PATH`.
Pull requests do not trigger workflows; security checks run within releases.
The [release workflow](.github/workflows/release.yaml) only builds and publishes
production images on pushes to `main` in `zoff-music/vibes-backend`, including
PR merges and direct commits, checking security on that exact pushed commit.
Forks and other branches cannot publish. Registry credentials
use a temporary Docker configuration that is removed after publishing or failure.

## Architecture

| Path | Responsibility |
| --- | --- |
| `cmd/server` | Process entrypoint |
| `server/server.go`, `server/router.go` | Client initialization, routing, middleware policies, and shutdown |
| `server/internal/handler` | Explicit HTTP handlers and scheduled app-event handlers |
| `server/internal/event` | Scheduled-event wiring and dispatch |
| `client/database` | PostgreSQL state including sessions, remote pairing, presence and jobs |
| `client/redis` | Replay streams, caches, short-lived claims and rate limits |
| `client/zoff` | Loopback HTTP client for agent tools |
| `client/plausible` | Activity event forwarding |
| `client/youtube`, `client/soundcloud` | Music-provider APIs |
| `client/gemini`, `client/jev` | Playlist generation and room-name moderation APIs |
| `vibe` | Domain types, payloads, validation, and narrow capability interfaces |
| `config`, `monitoring` | Configuration, tracing, and metrics |

Chat messages are limited to 500 characters, display names to 30, and new room
names/reservations to 100 after trimming. The backend validates inputs independently
of the frontend. Existing room reads are not rejected by creation limits.

See the [architecture](docs/ARCHITECTURE.md), [application flows](docs/FLOWS.md),
[API contract](docs/API.md), and [provider notes](docs/MUSIC-PROVIDERS.md).

## Key Conventions

- No service/repository layer: handlers receive narrow domain interfaces.
- Inject each concrete client once per handler.
- Keep handler flow explicit, including response and event construction.
- Use prepared, atomic SQL statements rather than Go-managed transactions.
- Separate row scanning from `toXxx` mapping; return domain structs with errors.
- Cancel requests and workers, drain servers, and wait before closing clients.

Read [AGENTS.md](AGENTS.md) and the
[backend skill](.agents/skills/vibes-backend/SKILL.md) before contributing.

### Database connection budget

Each backend process uses one `database/sql` pool with pgx and prepared statements.
`DATABASE_MAX_CONNECTIONS` defaults to 10. The idle limit defaults to the
smaller of 5 and the open limit, so parallel room, queue and playback requests
can reuse connections. Set `DATABASE_MAX_IDLE_CONNECTIONS` explicitly to override
this value. Zero disables idle connections. Budget the per-process open limit
across replicas, rolling deployments, migration jobs and other database clients.
`DATABASE_MAX_IDLE_TIME` defaults to `5m` and `DATABASE_MAX_LIFETIME` to `30m`.
Both accept Go durations; `0` disables the corresponding expiration. Idle capacity
allows reuse but is not a guaranteed minimum connection count. Connections and
prepared statements are retained until expiry or server/network closure.
