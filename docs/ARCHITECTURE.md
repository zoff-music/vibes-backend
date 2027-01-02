# Zoff Architecture

This document describes the high-level application architecture across the
`zoff-music/vibes-frontend`, `zoff-music/vibes-backend`, and
`zoff-music/vibes-migrator` repositories. It intentionally focuses on deployed
applications, shared boundaries, data stores, and external providers. The runtime
sections explain how those boundaries support live rooms and background work.

![Zoff application architecture](architecture.svg)

## Components

| Component | Responsibility |
| --- | --- |
| Platform | Server-rendered room pages, discovery, setup, search, chat, queue and playback. Also serves the Embed and Remote documents |
| Admin | Separate web app for room and user administration, live listeners, usage and conversion reports |
| Cast | Client-rendered Chromecast receiver with a room-scoped token |
| Desktop | Tauri 2 app for macOS, Windows and Linux with a Rust loopback server, native menus, media keys and a floating player |
| Raycast | macOS extension that sends search, add and skip commands to the active Desktop player over a local socket |
| Mobile | Expo Router app for iOS and Android phones and tablets |
| TV | One session layer with native Android TV and packaged Samsung Tizen renderers |
| Vibes backend | Go HTTP server for versioned REST, server-sent events (SSE), agent tools and scheduled work |
| PostgreSQL | Rooms, queues, playback, votes, sessions, presence, remote pairing, authorizations, jobs and usage data |
| Redis | Bounded event replay and delivery across instances, rate limits, expiring caches and short-lived claims |
| Vibes migrator | Separate job that applies PostgreSQL schema changes |
| Media providers | YouTube for MUSIC and WATCH, SoundCloud for MUSIC only |
| Gemini and JEV | Gemini suggests playlist candidates and room names. JEV reviews room names for moderation |
| Google Cast | Sender SDK, receiver runtime and messages between Cast-capable clients and the receiver |
| Plausible | Receives validated activity events through the backend proxy |

## Frontend architecture

The [frontend workspace](https://github.com/zoff-music/vibes-frontend#applications)
has seven directories under `apps/`. Platform and Admin render Preact on the
server with Smolter. Platform selects a separate document root for the iframe
player at `/embed/{id}` and the controller at `/remotes`. Both share Platform's
server, route tree and assets. Cast uses Smolter client loaders and actions
inside the receiver. The web server supplies its assets and runtime configuration.

Mobile uses Expo Router. TV shares a room session between React Native on
Android TV and a DOM renderer on Tizen. Desktop serves its client through
Rust on loopback and exposes native commands through a typed bridge.
[Raycast](https://github.com/zoff-music/vibes-frontend/tree/main/apps/raycast)
talks to Desktop over a Unix socket. Desktop runs each command with the
current room's permissions, so the extension needs no separate Zoff session.

The applications share seven packages through their declared exports.

- `@vibes/api` owns the typed HTTP transport, React-free REST requests and SSE
  subscriptions. Reusable SSE hooks manage connections. Apps own state updates.
- `@vibes/models` owns Valibot schemas and derived domain types.
- `@vibes/shared` supplies renderer-neutral hooks, stores, constants and utilities.
- `@vibes/ui` separates DOM controls and players (`/web`), React Native controls
  and players (`/native`), and common presentation logic and icons (`/shared`).
- `@vibes/serve` provides web serving, compression, metrics and tracing.
- `@vibes/tailwind` supplies themes, fonts and styling configuration.
- `@vibes/tracker` measures visits, interactions and room creation on eligible
  public pages.

## Backend architecture

| Component | Responsibility |
| --- | --- |
| `cmd/server` and `config` | Process startup and validated environment configuration |
| `server/server.go` | Concrete client initialization, dependency injection, and shutdown |
| `server/router.go` | Versioned routes and route-scoped session, permission, and rate-limit policies |
| `server/internal/handler` | Explicit HTTP request flows and bounded scheduled-event handlers |
| `server/internal/event` | Scheduled-event registration, timers, dispatch, and invocation tracing |
| `vibe` | Domain types, validation, event contracts, and narrow capability interfaces |
| `client/database` | Prepared atomic SQL, row scanning, and mapping to domain data |
| `client/redis` | Event retention and replay, caching, short-lived claims, rate limits and statistics |
| `client/youtube`, `client/soundcloud` | Search, metadata, playlist lookup and OAuth |
| `client/gemini`, `client/jev` | Playlist generation and room-name review |
| `client/zoff` | Loopback HTTP client for MCP tools calling the room API |
| `client/plausible` | Forwards validated activity events to the configured collector |
| `monitoring` | Shared request instrumentation, tracing and metrics |

Handlers receive narrow interfaces from `vibe`. They orchestrate the request
or scheduled task directly. Clients implement storage or provider operations
and do not call each other. `server/router.go` selects the version for each
operation. For example, `roomv2.go` handles settings and imports, while
`roomv3.go` handles queue edits, room summaries and the live room stream.

Database methods use context-aware prepared statements and bounded timeouts.
Row scanning is separate from `toXxx` domain mapping. Atomic statements and
guarded worker claims coordinate multiple backend instances without
Go-managed transactions.

## Runtime data flow

Frontend clients issue typed HTTPS requests through `@vibes/api` and subscribe
to room or remote SSE streams for live updates. The backend coordinates room and
playback state. PostgreSQL owns sessions, permissions, remote pairings,
presence, queues, playback, import progress and usage records. PostgreSQL
maintains counts per room and provider as queue entries change. Room details,
pagination and discovery read those counts without scanning entire playlists.

Redis holds expiring caches, rate limits, short-lived lookup claims and bounded
event streams. A cache miss reads PostgreSQL or requests fresh provider
verification. Scheduled handlers run inside the Go process and claim work in
PostgreSQL, so losing Redis keys preserves committed changes and pending jobs.

The backend calls provider APIs for search, metadata, playlists and
authorization. Playback applications use the providers’ official players or
SDKs. Cast senders communicate with the receiver through Google Cast media
messages. The receiver also uses the same API and SSE contracts as other players.

### Agent access

The [MCP endpoint](MCP.md)
runs in the same Go process. Public reads need no key. A write uses a key
issued by Platform to act with that browser session's room permissions and
votes. The MCP handler calls the local HTTP API through `client/zoff`, so
normal validation, rate limits, notifications and import workers still apply.
An agent request does not register a listener. See the [agent flow](flows/agents.md).

### Activity and page measurements

`POST /api/v1/activities` forwards validated events to Plausible. Separately,
Platform submits cumulative snapshots for eligible pages to
`POST /api/v1/measurements` without cookies. PostgreSQL keeps one observation
per view and merges later updates. Admin reads aggregate results through
`GET /api/v1/admin/measurements`. The [measurement flow](flows/measurements.md)
shows the two paths and their retention boundaries.

## MUSIC and WATCH rooms

Room type and playback mode are independent. PostgreSQL stores the immutable
`rooms.room_type` enum as `MUSIC` or `WATCH`; existing rooms were backfilled to
`MUSIC`. Both types use the same playlist-item storage and event infrastructure.

| Behaviour | MUSIC | WATCH |
| --- | --- | --- |
| Providers | YouTube and SoundCloud when configured and enabled | YouTube only |
| YouTube search and imports | Music-category videos | Videos across categories |
| Generation | Music-oriented prompt and candidates | Viewing-oriented prompt and candidates |
| Discovery and totals | MUSIC rooms, queued items, listeners | WATCH rooms, queued items, watchers |
| Playback authority | Server or host mode | Server or host mode |

Room-scoped search loads the stored type before choosing provider policy. Search
cache keys include the type, and additions/imports revalidate provider metadata
against the destination room. Both types reject live, made-for-kids, and
non-embeddable YouTube videos; age and regional restrictions remain represented
in provider metadata. WATCH does not apply a music-category or video-length
restriction. Public lists and community totals accept a room-type filter so the
two experiences do not mix results. Host identity and handovers travel through
room events and system activity, independently of room-administrator status.

## State and event delivery

| Channel | Responsibility |
| --- | --- |
| `/api/v1` | Session profiles, OAuth, provider configuration, reservations, generation jobs, MCP, analytics and administration |
| `/api/v2/room-resolutions` | Resolve a name or stored ID before entering a room |
| `/api/v2/rooms` | Creation, room details, settings, room admin sessions, playback, skips, failures and playlist imports |
| `/api/v2/rooms/{id}/search/{provider}` | Search using the stored room type and enabled providers |
| `/api/v3/rooms` and `/api/v3/rooms/public` | Room summaries by ID or public directory, including playback without joining a room |
| `/api/v3/rooms/{id}/items` | Paged queue reads and additions. The item ID subroute handles votes and removals |
| `/api/v3/rooms/{id}/events` | Room, queue, presence, host and playback updates over SSE |
| `/api/v2/stats` | Community counts filtered by room type |
| `/api/v1/rooms/{id}/messages` | POST chat messages and GET the chat/activity SSE stream |
| `/api/v2/remotes/{id}/events` | Paired-player state and targeted remote commands |
| `/api/v3/admin/events` | Protected stream of room changes for Admin |

Room event IDs support reconnect replay. A valid retained cursor resumes after
the last event; a new connection or expired cursor requires a fresh snapshot.
By default the v3 stream sends a queue snapshot followed by item deltas.
Paged clients can request `playlist=changes` and reload the visible range on
`playlist_changed`. With `playlist=none`, playback still includes the current
item. `members=false` retains counts while omitting member profiles. Start
without a cursor after changing filters. See [sessions and replay](flows/sessions.md).

Room events are published after the database change. A single Redis operation
appends related events in order, trims old records and expires each stream.
`ROOM_EVENT_REPLAY_MAX_EVENTS` and `ROOM_EVENT_REPLAY_MAX_AGE` default to 100
events and 15 minutes. A missing stream or an expired cursor triggers a fresh
snapshot. Bulk queue changes publish a signal. Only full-queue subscribers
load the replacement playlist from PostgreSQL.

Chat and room activity use the same bounded delivery mechanism. PostgreSQL
stores usage counters. Clients bound their rendered message history, and a
per-device chat preference hides chat locally without changing the room.

## Playlist imports and background work

The [import handler](flows/playlists.md) checks permissions, deduplicates
provider IDs and verifies the selection against cached metadata. It skips
known unavailable or ineligible items. Missing verification requires a fresh
lookup. One SQL statement stages the eligible items in order. A second
statement publishes the import only if the staged count matches. The response
returns an import ID and queued count without waiting for the worker to finish.

The import handler checks for work every 500 ms while idle and waits 100 ms
after processing an item. Importing into an empty room initializes playback.
Maintenance removes abandoned imports. The [playback worker](flows/playback.md)
checks every 100 ms while idle and waits 50 ms after advancing a room. Both
workers claim one item per invocation and skip rows locked by other workers.

YouTube provider lookups exclude videos marked as made for kids from searches,
direct track lookups, playlist imports, and generated selections. Playlist
responses report separate counts for made-for-kids and embedding exclusions.
YouTube additions require recently verified provider metadata in the shared
cache; expired previews must be loaded again instead of trusting client data.

Provider metadata refresh includes the currently selected playlist item, even when
paused, and broadcasts updated queue and playback metadata. A separate expiry
worker removes unrefreshed YouTube metadata after 25 days, independently of
provider availability or quota. It claims one room at a time and atomically
removes stale items and votes, clearing playback if its selected item expires.
Import cleanup also expires unfinished imports after one day.

## Sessions and permissions

Listeners and watchers use signed anonymous sessions, not required user accounts. Room
administrator authentication is scoped to that room; creating a room with an
administrator password also authenticates its creator. Global administration
has a separate protected session and permission boundary.

Room settings govern adding, skipping, duplicate tracks, queue behavior, and
public discovery. A worker advances playing items in either mode. Only the host
in host mode can play, pause or seek for everyone. Server-mode controls target
a single player. See [playback modes](flows/playback.md) and [skip rules](flows/skip.md).
The backend validates every mutation independently of which controls a client
shows. Chat text, display names, and newly created room names have server-side
length limits as well as frontend validation.

Remote pairing identifies an owner/player and a controller. Targeted player
commands remain distinct from room-wide state updates so a controller does not
become another listener or echo its own commands. Cast uses room-scoped tokens
instead of copying browser cookies to the receiver.

## Schema and release boundaries

The [migrator](https://github.com/zoff-music/vibes-migrator) owns numbered SQL
migrations and the [generated schema diagrams](https://github.com/zoff-music/vibes-migrator/tree/main/docs/db). The backend consumes that schema but does not migrate it at
startup. Schema-dependent changes are released in compatible order: migrator,
backend, then frontend consumers. Old and new application instances may overlap
during a rolling deployment.

The backend ships as a static Go binary in a scratch image. Platform, Admin
and Cast have separate web builds. Embed and Remote ship with Platform.
Desktop installers and Raycast bundles follow the desktop release. Mobile
and Android TV use Expo/EAS release builds. Tizen has a separately packaged
and signed web application.

## Process lifecycle

Startup initializes clients and statements before accepting requests and
starting scheduled work. Redis remains required even when rate limiting is off.
Shutdown cancels request and worker contexts, drains HTTP servers, and waits
for active goroutines before closing database, Redis, and provider clients.
This ordering prevents SSE readers and heartbeat handlers from using closed
dependencies during deployments.

Detailed user and system interactions are documented in [Application flows](FLOWS.md).
