# Agent Access

A Model Context Protocol (MCP) client connects to the Go backend over
Streamable HTTP. Reading rooms, queues and playback needs no key. To edit a
room, the user issues a key in [AI agent access](https://zoff.me/settings/agents).
The browser and agent then share the same votes, limits and room permissions.

```mermaid
sequenceDiagram
    actor User
    participant Platform
    participant Agent as MCP client
    participant MCP as MCP handler
    participant API as Room API
    participant DB as PostgreSQL
    participant Events as Redis room stream

    User->>Platform: Generate an agent key
    Platform->>MCP: POST /api/v1/mcp/keys with browser session
    MCP->>DB: Store the credential hash and expiry for this session
    MCP-->>Platform: Return the key once
    User->>Agent: Configure the key in the client's secret store
    Agent->>MCP: POST /api/v1/mcp to call add_song with a provider link
    MCP->>DB: Resolve the key to its session
    MCP->>API: Load the room and verify provider metadata as needed
    MCP->>API: POST /api/v3/rooms/{id}/items over loopback
    API->>DB: Apply the room rules and add the item or resolve a duplicate
    API->>Events: Publish the queue change
    Events-->>Platform: Update the queue over room SSE
    API-->>MCP: Item and vote outcome
    MCP-->>Agent: Tool result
```

An invalid or expired key fails even on reads. The agent has no global admin
access and opens no listener connection. Bulk additions use the normal
[playlist import worker](playlists.md). See the
[tool guide](../MCP.md)
for supported references, permissions and key rotation.
