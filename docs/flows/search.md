# Room Search and Provider Caching

YouTube and SoundCloud searches use the normalized Redis cache before spending
provider search quota. The room's immutable type selects the search policy:
MUSIC permits music-category YouTube results and SoundCloud, while WATCH permits
YouTube videos across categories. Both exclude live, made-for-kids, and
non-embeddable YouTube results. Search is scoped to the stored room type.

```mermaid
sequenceDiagram
    actor Listener
    participant Platform
    participant API as Vibes backend
    participant DB as PostgreSQL
    participant Cache as Redis
    participant Provider as Enabled media provider

    Listener->>Platform: Enter a search query
    Platform->>API: GET /api/v2/rooms/{id}/search/{provider}?q={query}
    API->>DB: Load room type and enabled sources
    DB-->>API: MUSIC or WATCH and provider settings
    API->>API: Reject disabled provider or SoundCloud in WATCH

    API->>Cache: Get or claim search by provider, room type and normalized query
    alt Cached result
        Cache-->>API: Matching items or cached empty result
    else Search claimed
        API->>Provider: Search with room-type policy
        Provider-->>API: Eligible items and restriction metadata
        API->>Cache: Store the normalized result
    end
    API->>DB: Record search usage
    API->>Cache: Cache verified items for additions and imports
    API-->>Platform: Search results
```

Redis checks the cache and grants a single expiring lookup claim in one
operation. Requests for the same normalized query, provider and room type
share the result. A waiting request releases its Redis connection between
checks. Search results and verified item metadata have separate lifetimes.
A cached search can supply fresh item entries for subsequent queue operations.
