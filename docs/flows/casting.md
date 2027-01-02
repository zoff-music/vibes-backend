# Cast Receiver Connection

The casting token is signed and scoped to one room. The receiver uses it as a
bearer token and then consumes the same room events as other playback clients.

```mermaid
sequenceDiagram
    actor Listener
    participant Sender as Cast sender
    participant API as Vibes backend
    participant Cast as Cast receiver
    participant DB as PostgreSQL
    participant Events as Redis room stream

    Listener->>Sender: Start casting
    Sender->>API: POST /api/v1/tokens/casting
    API->>DB: Check the room
    API-->>Sender: Signed room-scoped Cast token
    Sender->>Cast: Send roomId and castToken through the Cast SDK
    Cast->>API: Load room, queue, playback and providers
    API-->>Cast: Initial player data
    Cast->>API: GET /api/v3/rooms/{id}/events with bearer token
    API->>API: Validate token and room scope
    API->>Events: Subscribe to room changes
    API->>DB: Register receiver presence for the Cast owner
    Events-->>API: Playback and queue updates
    API-->>Cast: Deliver events over SSE
    Cast-->>Sender: Report player status through the Cast SDK
```

The receiver uses the official provider players. A Cast receiver contributes
one listener to the room summary only when there are no other listeners.
