# Sessions and Live Room Updates

## Join a room

Opening the room event stream registers and maintains an active listener. The
signed session cookie identifies a browser without requiring account creation.

```mermaid
sequenceDiagram
    actor Listener
    participant Platform
    participant API as Vibes backend
    participant DB as PostgreSQL
    participant Events as Redis room stream

    Listener->>Platform: Open room
    Platform->>API: GET /api/v2/rooms/{id}
    API->>DB: Load room, settings and generation state
    DB-->>API: Room
    API-->>Platform: Room response

    Platform->>API: GET /api/v3/rooms/{id}/events with optional cursor
    API->>Events: Prepare replay and subscribe after cursor
    API-->>Platform: Connected event

    alt New connection or cursor outside retention
        API->>DB: Load queue, playback and listener state
        API-->>Platform: Initial snapshot and event cursor
    else Retained cursor
        Events-->>API: Events after last received ID
        API-->>Platform: Replay incremental updates
    end

    loop Every five seconds while connected
        API->>DB: Update participant heartbeat
    end

    API->>Events: Publish listener count
    Events-->>API: users_update and subsequent room mutations
    API-->>Platform: Incremental events with IDs
```

The v3 stream starts with `playlist_items_snapshot` when necessary, then delivers
individual item changes and typed MUSIC/WATCH room state. Clients persist the
delivered cursor and reconnect using `Last-Event-ID` or `lastEventId`.

Queue delivery on `GET /api/v3/rooms/{id}/events` is optional.

- The default `playlist=full` keeps snapshots and individual item changes.
- With `playlist=changes`, a snapshot or queue change sends `playlist_changed`
  with JSON `true`. Paged clients can coalesce notifications and request just
  their visible range from the items endpoint. Refresh on the first signal too,
  so changes between rendering a page and opening the stream are reflected.
- With `playlist=none`, the server skips queue reads and queue events. The
  current item remains part of the playback event.

Set `members=false` to omit member profiles and keep the listener count.
Filtered events still advance the cursor. Start without a cursor when changing
the selection so the newly requested data gets a fresh snapshot.

Chat uses a separate messages stream, so clients can opt out of that UI without
dropping room playback updates. See [chat and room activity](messages.md).

## Set a room password or authenticate as room administrator

The room-session endpoint handles first-time password setup and subsequent
administrator authentication. Passwords are stored only as bcrypt hashes.

```mermaid
sequenceDiagram
    actor User
    participant Platform
    participant API as Vibes backend
    participant DB as PostgreSQL
    participant Events as Room event stream

    User->>Platform: Submit room password
    Platform->>API: POST /api/v2/rooms/{id}/sessions
    API->>DB: Load room and password state

    alt Room does not have a password yet
        DB->>DB: Hash and store submitted password
        DB->>DB: Elevate session as room administrator
        DB-->>API: Admin authenticated, first-time setup
        API->>Events: Publish settings_update
        API-->>Platform: Admin session and updated room
    else Room already has a password
        DB->>DB: Compare submitted password with stored hash
        alt Password matches
            DB->>DB: Elevate session as room administrator
            DB-->>API: Admin authenticated
            API-->>Platform: Admin session and room
        else Password does not match
            DB-->>API: Authentication rejected
            API-->>Platform: 403 Forbidden
        end
    end
```
