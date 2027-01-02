# Sessions and Live Room Updates

## Join a room

Reading a room or its summary does not join it. The v3 event stream maintains
presence. Existing signed listeners register on connection. A new cookie-less
session must last until its first heartbeat. Remote controllers do not register
as listeners.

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

    opt Existing listener or Cast session
        API->>DB: Register presence and client and device categories
    end
    alt New connection or cursor outside retention
        API->>DB: Load room, playback and requested queue data
        API-->>Platform: Initial state and event cursor
    else Retained cursor
        Events-->>API: Events after last received ID
        API-->>Platform: Replay selected updates
    end
    API->>DB: Read room presence
    API->>Events: Publish user count and members
    loop Every five seconds for a listening session
        API->>DB: Refresh participant heartbeat and read presence
        opt Presence changed
            API->>Events: Publish changed count or members
        end
    end
    Events-->>API: Presence and subsequent room mutations
    API-->>Platform: Incremental events with IDs
```

Reconnect with the last delivered cursor in `Last-Event-ID` or `lastEventId`.
Choose the queue payload on `GET /api/v3/rooms/{id}/events`.

| Selection | Initial state and subsequent updates |
| --- | --- |
| `playlist=full` (default) | `playlist_items_snapshot` followed by individual item changes and occasional replacement snapshots |
| `playlist=changes` | `playlist_changed` with JSON `true`. Fetch the visible range from `GET /api/v3/rooms/{id}/items` on the first signal and after changes |
| `playlist=none` | No queue reads or events. Playback still carries the current item |

`members=false` omits member profiles and keeps the listener count. Filtered
events still advance the cursor. Start without a cursor when changing filters
to request a fresh snapshot. The server sends keepalive comments every 15 seconds.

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
    API->>DB: Read the room password hash
    DB-->>API: Current hash or empty value

    alt Room does not have a password yet
        API->>API: Hash the submitted password
        API->>DB: Set the first password hash
        API->>DB: Grant admin access if the hash still matches
        DB-->>API: Admin authenticated, first-time setup
        API->>Events: Publish settings_update
        API-->>Platform: Admin session and updated room
    else Room already has a password
        API->>API: Compare submitted password with stored hash
        alt Password matches
            API->>DB: Grant admin access if the hash still matches
            DB-->>API: Admin authenticated
            API-->>Platform: Admin session and room
        else Password does not match
            API-->>Platform: 403 Forbidden
        end
    end
```
