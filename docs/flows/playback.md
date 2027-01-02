# Playback Modes

MUSIC and WATCH share these playback modes. Room type controls provider and
content policy; it does not replace the separate server/host authority setting.
The current clients use v2 playback contracts and the v3 room event stream.

## Server mode

Play, pause and seek affect only the local player in server mode. The backend
rejects shared commands with `403`. A [paired remote](remote.md) can target
one player without changing playback for the room.

The playback worker advances playing items in **both** modes. It checks every
100 ms while idle and waits 50 ms after a successful advance. An item becomes
eligible 100 ms before its scheduled end. The worker prioritizes rooms with
active listeners or Cast receivers, then the oldest playback updates. It
checks the current duration while claiming a single row and skips rows held
by other workers. Paused items do not advance.

```mermaid
sequenceDiagram
    actor Listener
    participant Platform
    participant API as Vibes backend
    participant DB as PostgreSQL
    participant Events as Room event stream

    Listener->>Platform: Play, pause or seek locally
    Platform->>Platform: Adjust the provider player on this device

    loop Backend review when a playing item is due
        API->>DB: Claim one due playback
        DB->>DB: Advance to next queued playlist item
        DB-->>API: New playback state
        API->>DB: Look up the previous item's new position
        API->>Events: Publish playback_update
        alt Previous item remains in queue
            API->>Events: Publish playlist_item_updated with position
        else Previous item was removed
            API->>Events: Publish playlist_item_removed
        end
        Events-->>Platform: Apply next playlist item
    end
```

## Host mode

The active host is authoritative for shared play, pause, and seek actions.
Listeners may still use provider controls locally until the host sends another
authoritative update.

```mermaid
sequenceDiagram
    actor Host
    actor Listener
    participant HostUI as Host platform
    participant API as Vibes backend
    participant DB as PostgreSQL
    participant Events as Room event stream
    participant ListenerUI as Listener platform

    Listener->>ListenerUI: Adjust provider player locally
    Host->>HostUI: Play, pause or seek
    HostUI->>API: PUT /api/v2/rooms/{id}/states
    API->>DB: Verify the current host

    alt Caller is the host
        API->>DB: Persist authoritative playback state
        API->>Events: Publish playback_update
        API-->>HostUI: Playback state
        Events-->>ListenerUI: Apply host playback state
    else Caller is not the host
        API-->>HostUI: Action rejected
    end

    opt Host becomes inactive
        API->>DB: Elect a replacement if an eligible participant is active
        API->>Events: Publish new_host
        API->>Events: Publish host handover system activity
        Events-->>ListenerUI: Host assignment update
    end
```

Host badges are independent of administrator badges. New chat entries carry
the sender's host status. Host handovers notify connected participants and the
new host; the host's authoritative player does not offer a reset-to-host action.
