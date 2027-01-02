# Playlist Item Operations

## Add an item

The frontend submits normalized metadata returned by an enabled provider. The
backend validates the room type and source before inserting the item. MUSIC
uses song wording in the UI; WATCH uses video wording. Both use the same v3
playlist-item endpoints and v3 events.

Manual additions receive the adding listener's vote. Their queue position is
determined by the database's vote and timestamp ordering, not by appending the
item in the client. A position query returns the affected item and queue size.
The v3 stream receives `playlist_item_updated` with the item and its zero-based
`position`. Clients insert missing items as well as move existing items for this
event. Background imports append unvoted items through `playlist_item_added`.

```mermaid
sequenceDiagram
    actor Listener
    participant Platform
    participant API as Vibes backend
    participant DB as PostgreSQL
    participant Events as Room event stream

    Listener->>Platform: Select Add song or Add video
    Platform->>API: POST /api/v3/rooms/{id}/items
    API->>DB: Load room and permissions
    DB-->>API: Room settings
    API->>API: Validate session, room type, source and cached metadata
    API->>DB: Add playlist item atomically
    DB-->>API: Added or existing item result
    API->>DB: Read item position and queue size
    opt First item in the room
        API->>DB: Start playback only if still idle
    end
    API->>Events: Publish playlist_item_updated and any playback_update in order

    API-->>Platform: 201 added or 200 existing item with vote outcome
    Events-->>Platform: Updated playlist and playback
```

## Remove an item

Removing an item is restricted to a room administrator.

```mermaid
sequenceDiagram
    actor Admin as Room administrator
    participant Platform
    participant API as Vibes backend
    participant DB as PostgreSQL
    participant Events as Room event stream

    Admin->>Platform: Remove item
    Platform->>API: DELETE /api/v3/rooms/{id}/items/{itemId}
    API->>DB: Load room and administrator status
    DB-->>API: Room permissions

    alt User is a room administrator
        API->>DB: Delete item, clear its votes and stop it if playing
        DB-->>API: Removed ID and title
        API->>Events: Publish playlist_item_removed with the ID
        API-->>Platform: 204 No Content
        Events-->>Platform: Updated playlist
    else User is not an administrator
        API-->>Platform: 403 Forbidden
    end
```

## Vote for an item

Each signed session can vote once for a given item. Votes affect playlist order
but do not replace the listener's local player state.

```mermaid
sequenceDiagram
    actor Listener
    participant Platform
    participant API as Vibes backend
    participant DB as PostgreSQL
    participant Events as Room event stream

    Listener->>Platform: Vote for item
    Platform->>API: POST /api/v3/rooms/{id}/items/{itemId}
    API->>DB: Record vote for session and playlist item

    alt Session already voted
        DB-->>API: Already-voted error
        API-->>Platform: 409 Conflict
    else Vote accepted
        DB-->>API: Vote recorded
        API->>DB: Read the voted item and its new position
        API->>Events: Publish playlist_item_updated with new position
        API-->>Platform: 204 No Content
        Events-->>Platform: Updated playlist order
    end
```
