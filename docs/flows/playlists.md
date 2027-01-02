# Playlist Staging and Incremental Import

## Import a provider playlist

The HTTP handler checks room permissions and enabled providers before staging
an import. WATCH accepts eligible YouTube videos across categories. MUSIC
accepts YouTube music videos and enabled SoundCloud tracks. Live, made-for-kids
and non-embeddable YouTube videos are excluded.

```mermaid
sequenceDiagram
    actor Listener
    participant App
    participant API as Vibes backend
    participant Cache as Verified provider metadata in Redis
    participant DB as PostgreSQL
    participant Worker as Import app event
    participant Events as Redis room stream

    Listener->>App: Import selected playlist items
    App->>API: POST /api/v2/rooms/{id}/playlists
    API->>DB: Read room type, settings and administrator state
    API->>API: Check permissions, sources and item references
    API->>Cache: Read verified metadata by provider and source ID
    Cache-->>API: Cached items and known unavailable entries
    API->>API: Deduplicate, skip unavailable items and enforce room type
    alt Verification missing or no eligible items remain
        API-->>App: 400 with a reason
    else Eligible items remain
        API->>DB: Stage ordered items in one insert
        API->>DB: Publish import only if the count matches
        API-->>App: 202 with importId and queuedCount
        loop Check after 500 ms idle or 100 ms after processing an item
            Worker->>DB: Claim one pending item with a retry lease
            Worker->>DB: Add item or resolve its existing identity
            DB-->>Worker: Playlist item and playback result
            opt New item or retry
                Worker->>Events: Publish queue changes and any playback update
                Events-->>API: Queue delta or change signal on retry
                API-->>App: Deliver queue updates for the selected SSE mode
            end
            Worker->>DB: Complete pending item after successful publication
        end
    end
```

The staging request has a two-minute budget. PostgreSQL expands the array
of verified items with `WITH ORDINALITY` to preserve selection order. Workers
can see the items only after the import record exists. Failed staging triggers
cleanup, and maintenance removes abandoned work. An empty room starts playing
when the first item arrives.

Failed event publication leaves the pending item available for a bounded retry.
A retry resolves the existing item ID even in rooms that allow duplicates and
publishes a queue change signal. Full-queue subscribers receive the current
PostgreSQL snapshot and paged subscribers can reload their visible range.

## Scheduled metadata checks

New playlist entries and successful metadata refreshes schedule the next check
five days later. Existing due dates remain unchanged until an entry is refreshed.
The worker claims one due `(provider, sourceId)` every second, with a five-minute retry lease
and a 24-hour delay for provider quota errors.

A skip may include `errorCode` and `playlistItemId`. After skip permissions are
validated, a report matching the skipped item (or the current item for a skip
vote) makes its metadata refresh due immediately. Stale reports cannot flag the
next track. Reports request verification; they never directly remove content.
YouTube metadata confirming embedding is disabled removes the item and publishes
queue removal and playback updates, as do missing, live, and made-for-kids videos.

Each claim leases all matching playlist entries together, including duplicates
in other rooms. One provider result updates or removes those entries atomically,
then publishes a queue change signal and playback update for each room with a
visible change. Unchanged metadata only advances the refresh deadline. A
PostgreSQL regression test with 200,000 entries and 5,000 unique IDs verifies
exactly 5,000 scheduled jobs, with no duplicate jobs left due. Provider namespaces
remain separate. Advisory and row locks coordinate concurrent backend pods.

Verified results are also shared in Redis by `(provider, sourceId)` for five
days, protecting provider calls when a new duplicate arrives after a source was
checked. Completion and quota backoff are fenced by the database lease timestamp;
a newer error-triggered check is not overwritten by an older job. No migration
or bulk rescheduling of existing deadlines is required.

Cached results retain the original verification time: reading one does not
extend its freshness or schedule another five days from the cache read. An
error-triggered skip marks the row due at its last verification time, which the
worker recognizes as a request to bypass cached metadata. Existing future due
dates remain untouched. Transient provider failures and quota errors are not
cached as unavailable content. Redis claim ownership is checked before publishing
results so an expired worker cannot replace a newer result.
