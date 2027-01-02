# Public Page Measurements

Platform loads `@vibes/tracker` on eligible public pages. Its snapshots
measure engagement and room creation. The activity proxy sends a separate
event stream to Plausible. Both endpoints honor browser privacy signals.

```mermaid
sequenceDiagram
    participant Platform
    participant API as Vibes backend
    participant DB as PostgreSQL
    participant Admin
    participant Plausible

    loop Initial view and subsequent changes
        Platform->>API: POST /api/v1/measurements without cookies
        API->>API: Validate page, placement and counters
        API->>DB: Insert or merge the same view's cumulative snapshot
        API-->>Platform: 204 No Content
    end
    Admin->>API: GET /api/v1/admin/measurements with admin session
    API->>DB: Aggregate the requested dates and filters
    DB-->>API: Visit, engagement and conversion totals
    API-->>Admin: Aggregate report
    opt Separate activity event
        Platform->>API: POST /api/v1/activities
        API->>Plausible: Forward validated event without app credentials
        API-->>Platform: 202 Accepted
    end
```

Snapshots use a random view ID and fixed labels. Repeated submissions cannot
lower recorded progress. The first setup visit for a Start room experiment
is a subset of all visits in its group. Adding those two counts together
would double-count visits. The backend uses room and presence data for live
listener counts, independently of browser measurements.

Every five minutes a scheduled handler deletes up to 5,000 measurement rows
older than 60 days per instance. See the
[tracker documentation](https://github.com/zoff-music/vibes-frontend/tree/main/packages/tracker)
for page selection, opt-outs and experiment assignment.
