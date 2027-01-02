# Skip the Current Playlist Item

When skipping is disabled, only a room administrator may skip. Host mode
also rejects callers who are neither the host nor an administrator. An
eligible host skips immediately. Otherwise democratic voting applies when
enabled for participants. Both MUSIC and WATCH use these checks.

```mermaid
sequenceDiagram
    actor Listener
    participant Platform
    participant API as Vibes backend
    participant DB as PostgreSQL
    participant Events as Room event stream

    Listener->>Platform: Skip current item
    Platform->>API: POST /api/v2/rooms/{id}/skips
    API->>DB: Evaluate mode, permissions and skip settings

    alt Skip is forbidden
        DB-->>API: Host-only or disabled error
        API-->>Platform: 403 Forbidden
    else More democratic votes are required
        DB-->>API: Current and required vote counts
        API->>Events: Publish skip_vote
        API-->>Platform: Vote result
        Events-->>Platform: Updated skip count
    else Item is skipped
        DB->>DB: Select next playlist item and update playback
        DB-->>API: New playback state
        API->>DB: Read the skipped item's position if it remains
        API->>Events: Publish playlist_item_updated or playlist_item_removed
        API->>Events: Publish playback_update
        API-->>Platform: Skip result
        Events-->>Platform: New item and playlist
    end
```
