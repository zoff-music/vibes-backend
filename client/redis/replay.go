package redis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	redigo "github.com/gomodule/redigo/redis"
	"github.com/zoff-music/vibes-backend/monitoring/tracing"
	"github.com/zoff-music/vibes-backend/vibe"
)

type eventStreams struct {
	prefix    string
	pool      *redigo.Pool
	maxEvents int
	maxAge    time.Duration
}

func (c *Client) NotifyRemoteUpdateV2(
	ctx context.Context,
	remoteID string,
	event vibe.RemoteEventV2,
) error {
	span, ctx := tracing.StartSpanFromContext(ctx, "NotifyRemoteUpdateV2")
	defer span.End()

	data, err := json.Marshal(vibe.RemoteEventRecord{Version: 2, Event: event})
	if err != nil {
		return fmt.Errorf("error marshaling remote event in NotifyRemoteUpdate: %w", err)
	}

	err = c.events.append(ctx, streamEntry{topic: remoteTopicName(remoteID), data: data})
	if err != nil {
		return fmt.Errorf("error appending remote event in NotifyRemoteUpdate: %w", err)
	}

	return nil
}

func (c *Client) NotifyRoomUpdateV3(
	ctx context.Context,
	roomID string,
	event vibe.RoomEventV3,
) error {
	span, ctx := tracing.StartSpanFromContext(ctx, "NotifyRoomUpdateV3")
	defer span.End()

	err := c.NotifyRoomUpdatesV3(ctx, roomID, []vibe.RoomEventV3{event})
	if err != nil {
		return fmt.Errorf("error publishing room event in NotifyRoomUpdateV3: %w", err)
	}
	return nil
}

func (c *Client) NotifyRoomUpdatesV3(
	ctx context.Context,
	roomID string,
	events []vibe.RoomEventV3,
) error {
	span, ctx := tracing.StartSpanFromContext(ctx, "NotifyRoomUpdatesV3")
	defer span.End()

	entries := make([]streamEntry, 0, len(events)+1)
	adminChanged := false
	for _, event := range events {
		event.Version = 3
		data, err := json.Marshal(event)
		if err != nil {
			return fmt.Errorf("error marshaling room event in NotifyRoomUpdatesV3: %w", err)
		}

		topic := roomTopicName(roomID)
		if event.Type == vibe.MessageEvent || event.Type == vibe.SettingsActivityEvent {
			topic = "chat:" + roomID
		}

		entries = append(entries, streamEntry{topic: topic, data: data})

		if event.Type == vibe.SettingsUpdate || event.Type == vibe.UsersUpdate ||
			event.Type == vibe.PlaylistChanged || event.Type == vibe.PlaylistItemsUpdate ||
			event.Type == vibe.PlaylistItemAdded ||
			event.Type == vibe.PlaylistItemUpdated || event.Type == vibe.PlaylistItemRemoved {
			adminChanged = true
		}
	}

	if adminChanged {
		data, err := json.Marshal(vibe.AdminRoomChange{ID: roomID})
		if err != nil {
			return fmt.Errorf("error marshaling admin room change in NotifyRoomUpdatesV3: %w", err)
		}
		entries = append(entries, streamEntry{topic: vibe.AdminRoomChangesTopic, data: data})
	}

	err := c.events.append(ctx, entries...)
	if err != nil {
		return fmt.Errorf("error publishing room events in NotifyRoomUpdatesV3: %w", err)
	}
	return nil
}

// PrepareReplay stays untraced: it runs inside SSE handlers whose context lives for the whole
// connection, so a span here would join a trace lasting as long as that connection.
func (c *Client) PrepareReplay(
	ctx context.Context,
	topicName string,
	lastEventID string,
) (*vibe.ReplaySubscription, error) {
	if c.events == nil {
		return nil, fmt.Errorf("error preparing room event replay: replay is not initialized")
	}

	replay, err := c.events.prepare(ctx, topicName, lastEventID)
	if err != nil {
		return nil, fmt.Errorf("error preparing room event replay: %w", err)
	}

	return replay, nil
}

// SubscribeFrom keeps the caller's context untraced because it owns a replay
// subscription that may poll for longer than five minutes.
func (c *Client) SubscribeFrom(
	ctx context.Context,
	topicName string,
	afterID string,
) (*vibe.SubscriptionContainer, error) {
	if c.events == nil {
		return nil, fmt.Errorf("error subscribing to room events: replay is not initialized")
	}

	subscription, err := c.events.subscribe(ctx, topicName, afterID, true)
	if err != nil {
		return nil, fmt.Errorf("error subscribing to room events: %w", err)
	}

	return &vibe.SubscriptionContainer{Subscription: subscription}, nil
}

// Subscribe keeps the caller's context untraced because the subscription can
// outlive five minutes; a span must not cover the connection's lifetime.
func (c *Client) Subscribe(
	ctx context.Context,
	topicName string,
) (*vibe.SubscriptionContainer, error) {
	if c.events == nil {
		return nil, fmt.Errorf("error subscribing to events: streams are not initialized")
	}

	replay, err := c.events.prepare(ctx, topicName, "")
	if err != nil {
		return nil, fmt.Errorf("error preparing events in Subscribe: %w", err)
	}

	subscription, err := c.events.subscribe(
		ctx,
		topicName,
		replay.AfterID,
		false,
	)
	if err != nil {
		return nil, fmt.Errorf("error subscribing to events in Subscribe: %w", err)
	}

	return &vibe.SubscriptionContainer{Subscription: subscription}, nil
}

type streamEntry struct {
	topic string
	data  []byte
}

// Keep related room, chat and admin events in publication order. Expiry is
// part of the write even if the publisher disconnects before reading the reply.
func (r *eventStreams) append(ctx context.Context, entries ...streamEntry) error {
	if len(entries) == 0 {
		return nil
	}
	if r == nil || r.pool == nil {
		return fmt.Errorf("error appending events: streams are not initialized")
	}

	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	connection, err := r.pool.GetContext(cctx)
	if err != nil {
		return fmt.Errorf("error getting redis connection in append: %w", err)
	}
	defer closeConnection(connection)

	args := redigo.Args{appendEventsScript, len(entries)}
	for _, entry := range entries {
		args = args.Add(r.key(entry.topic))
	}
	args = args.Add(replayCutoffID(time.Now(), r.maxAge), r.maxEvents, max(r.maxAge.Milliseconds(), int64(1)), replayEventField)
	for _, entry := range entries {
		args = args.Add(entry.data)
	}

	_, err = redigo.DoContext(connection, cctx, "EVAL", args...)
	if err != nil {
		return fmt.Errorf("error appending redis stream events in append: %w", err)
	}
	return nil
}

// Free old snapshots before allocating each new record, including at the
// memory limit. A batch may contain more than one entry for the same stream.
const appendEventsScript = `
local keep = tonumber(ARGV[2]) - 1
for i, key in ipairs(KEYS) do
    redis.call('XTRIM', key, 'MINID', ARGV[1])
    redis.call('XTRIM', key, 'MAXLEN', keep)
    redis.call('XADD', key, '*', ARGV[4], ARGV[4+i])
    redis.call('PEXPIRE', key, ARGV[3])
end
return #KEYS
`

func replayCutoffID(now time.Time, maxAge time.Duration) string {
	result := fmt.Sprintf("%d-0", now.Add(-maxAge).UnixMilli())
	return result
}

func (r *eventStreams) prepare(
	ctx context.Context,
	topicName string,
	lastEventID string,
) (*vibe.ReplaySubscription, error) {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	connection, err := r.pool.GetContext(cctx)
	if err != nil {
		return nil, fmt.Errorf("error getting redis connection in prepare: %w", err)
	}
	defer closeConnection(connection)

	key := r.key(topicName)
	bounds, err := redigo.Strings(redigo.DoContext(connection, cctx, "EVAL", replayBoundsScript, 1, key))
	if err != nil {
		return nil, fmt.Errorf("error reading redis stream bounds in prepare: %w", err)
	}
	if len(bounds) == 0 {
		return &vibe.ReplaySubscription{
			AfterID:          initialStreamID,
			RequiresSnapshot: true,
		}, nil
	}

	if len(bounds) != 2 {
		return nil, fmt.Errorf("error reading redis stream bounds in prepare: expected first and last IDs")
	}
	firstID, lastID := bounds[0], bounds[1]
	normalizedLastEventID := strings.TrimSpace(lastEventID)
	if normalizedLastEventID == "" {
		return &vibe.ReplaySubscription{
			AfterID:          lastID,
			RequiresSnapshot: true,
		}, nil
	}

	// A busy stream can outlive its oldest event between writes.
	cutoff := time.Now().Add(-r.maxAge).UnixMilli()
	valid, err := replayIDWithinBounds(normalizedLastEventID, firstID, lastID, cutoff)
	if err != nil || !valid {
		return &vibe.ReplaySubscription{
			AfterID:          lastID,
			RequiresSnapshot: true,
		}, nil
	}

	return &vibe.ReplaySubscription{
		AfterID:          normalizedLastEventID,
		RequiresSnapshot: false,
	}, nil
}

// subscribe passes the original context to the long-running reader. Starting
// a span here would attach a finished setup span to the subscription lifetime.
func (r *eventStreams) subscribe(
	ctx context.Context,
	topicName string,
	afterID string,
	roomEvents bool,
) (*streamSubscription, error) {
	if r.pool == nil {
		return nil, fmt.Errorf("error creating replay subscription in subscribe: redis pool is nil")
	}

	cursor := strings.TrimSpace(afterID)
	if cursor == "" {
		cursor = initialStreamID
	}
	_, err := parseStreamID(cursor)
	if err != nil {
		return nil, fmt.Errorf("error parsing replay cursor in subscribe: %w", err)
	}

	subscriptionContext, cancel := context.WithCancel(ctx)
	subscription := &streamSubscription{
		cancel:     cancel,
		done:       make(chan bool),
		key:        r.key(topicName),
		topic:      topicName,
		messages:   make(chan []byte, roomEventSubscriptionBufferSize),
		streams:    r,
		readCount:  min(r.maxEvents, replayReadBatchSize),
		roomEvents: roomEvents,
	}

	go subscription.listen(subscriptionContext, cursor)

	return subscription, nil
}

type streamSubscription struct {
	cancel     context.CancelFunc
	done       chan bool
	key        string
	topic      string
	messages   chan []byte
	once       sync.Once
	streams    *eventStreams
	readCount  int
	roomEvents bool
}

func (s *streamSubscription) Destroy() {
	s.once.Do(func() {
		s.cancel()
		<-s.done
	})
}

func (s *streamSubscription) Listen() chan []byte {
	return s.messages
}

// listen intentionally has no span: this polling loop lasts until the client
// disconnects and can run for much longer than five minutes.
func (s *streamSubscription) listen(ctx context.Context, cursor string) {
	defer close(s.done)
	defer close(s.messages)

	currentCursor := cursor
	for {
		if ctx.Err() != nil {
			return
		}

		messages, err := s.read(ctx, currentCursor)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("error reading replay stream for %s: %v", s.key, err)
			if !waitForReplayRetry(ctx) {
				return
			}
			continue
		}

		// Room and admin deltas cannot safely skip a trimmed stream segment. Closing the
		// subscription makes the consumer reconnect for a complete snapshot.
		if (s.roomEvents || s.topic == vibe.AdminRoomChangesTopic) && len(messages) > 0 && currentCursor != initialStreamID {
			replay, err := s.streams.prepare(ctx, s.topic, currentCursor)
			if err != nil {
				log.Printf("error checking stream continuity: %v", err)
				return
			}
			if replay.RequiresSnapshot {
				return
			}
		}

		deliveries := messages
		if s.roomEvents {
			deliveries = compactReplayMessages(messages)
		}

		for _, message := range deliveries {
			// Compaction can discard earlier item deltas. Promote the retained
			// queue record to its full snapshot for versioned subscribers.
			// The original stored event and stream cursor remain unchanged.
			if s.roomEvents {
				event, err := vibe.ParseRoomEvent(message.Data)
				if err != nil {
					log.Printf("error decoding retained room event: %v", err)
					return
				}

				event.ID = message.ID
				if len(messages) > 1 && message.Type == vibe.PlaylistItemsUpdate {
					// Without a delta override, ToRoomEventV3Payload uses the snapshot.
					event.Compact = nil
				}

				message.Data, err = json.Marshal(event)
				if err != nil {
					log.Printf("error encoding compacted queue snapshot: %v", err)
					return
				}
			}

			select {
			case <-ctx.Done():
				return
			case s.messages <- message.Data:
				currentCursor = message.ID
			}
		}
	}
}

func (s *streamSubscription) read(
	ctx context.Context,
	cursor string,
) ([]streamMessage, error) {
	connection, err := s.streams.pool.GetContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("error getting redis connection in read: %w", err)
	}
	defer closeConnection(connection)

	reply, err := redigo.DoContext(
		connection,
		ctx,
		"XREAD",
		"BLOCK",
		replayBlockMilliseconds,
		"COUNT",
		s.readCount,
		"STREAMS",
		s.key,
		cursor,
	)
	streams, err := redigo.Values(reply, err)
	if errors.Is(err, redigo.ErrNil) {
		return []streamMessage{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("error parsing stream list in read: %w", err)
	}

	messages := []streamMessage{}
	for _, rawStream := range streams {
		stream, err := redigo.Values(rawStream, nil)
		if err != nil {
			return nil, fmt.Errorf("error parsing stream in read: %w", err)
		}
		if len(stream) != 2 {
			return nil, fmt.Errorf("error parsing stream in read: expected two values")
		}

		entries, err := redigo.Values(stream[1], nil)
		if err != nil {
			return nil, fmt.Errorf("error parsing stream entries in read: %w", err)
		}
		for _, rawEntry := range entries {
			entry, err := redigo.Values(rawEntry, nil)
			if err != nil {
				return nil, fmt.Errorf("error parsing entry in read: %w", err)
			}
			if len(entry) != 2 {
				return nil, fmt.Errorf("error parsing entry in read: expected two values")
			}

			id, err := redigo.String(entry[0], nil)
			if err != nil {
				return nil, fmt.Errorf("error parsing id in read: %w", err)
			}
			fields, err := redigo.StringMap(entry[1], nil)
			if err != nil {
				return nil, fmt.Errorf("error parsing fields in read: %w", err)
			}
			data, ok := fields[replayEventField]
			if !ok {
				return nil, fmt.Errorf("error parsing fields in read: event is missing")
			}

			eventData := []byte(data)
			eventType := ""
			if s.roomEvents {
				var event vibe.RoomEventHeader
				err := json.Unmarshal(eventData, &event)
				if err != nil {
					return nil, fmt.Errorf("error unmarshaling room event in read: %w", err)
				}
				eventType = event.Type
			}

			messages = append(messages, streamMessage{ID: id, Data: eventData, Type: eventType})
		}
	}

	return messages, nil
}

type streamMessage struct {
	ID   string
	Data []byte
	Type string
}

func compactReplayMessages(messages []streamMessage) []streamMessage {
	keep := make([]bool, len(messages))
	latestOnlySeen := make(map[string]bool)
	queueSnapshotSeen := false
	usersSnapshotSeen := false

	for index := len(messages) - 1; index >= 0; index-- {
		messageType := messages[index].Type
		switch messageType {
		case vibe.PlaylistChanged, vibe.PlaylistItemsUpdate:
			if !queueSnapshotSeen {
				keep[index] = true
				queueSnapshotSeen = true
			}
		case vibe.PlaylistItemAdded, vibe.PlaylistItemUpdated, vibe.PlaylistItemRemoved:
			keep[index] = !queueSnapshotSeen
		case vibe.UsersUpdate:
			if !usersSnapshotSeen {
				keep[index] = true
				usersSnapshotSeen = true
			}
		case vibe.UserJoined, vibe.UserLeft:
			keep[index] = !usersSnapshotSeen
		case vibe.PlaybackUpdate,
			vibe.MembersUpdate,
			vibe.SettingsUpdate,
			vibe.SkipVoteEvent,
			vibe.NewHost,
			vibe.GenerationUpdate:
			if !latestOnlySeen[messageType] {
				keep[index] = true
				latestOnlySeen[messageType] = true
			}
		default:
			keep[index] = true
		}
	}

	compacted := make([]streamMessage, 0, len(messages))
	for index, message := range messages {
		if keep[index] {
			compacted = append(compacted, message)
		}
	}

	return compacted
}

type streamID struct {
	Milliseconds int64
	Sequence     int64
}

// Read one consistent pair of IDs without transferring snapshot payloads to Go.
const replayBoundsScript = `
local first = redis.call('XRANGE', KEYS[1], '-', '+', 'COUNT', 1)
if #first == 0 then return {} end
local last = redis.call('XREVRANGE', KEYS[1], '+', '-', 'COUNT', 1)
return {first[1][1], last[1][1]}
`

func replayIDWithinBounds(candidate string, first string, last string, cutoff int64) (bool, error) {
	candidateID, err := parseStreamID(candidate)
	if err != nil {
		return false, fmt.Errorf("error parsing candidate stream id in replayIDWithinBounds: %w", err)
	}
	firstID, err := parseStreamID(first)
	if err != nil {
		return false, fmt.Errorf("error parsing first stream id in replayIDWithinBounds: %w", err)
	}
	lastID, err := parseStreamID(last)
	if err != nil {
		return false, fmt.Errorf("error parsing last stream id in replayIDWithinBounds: %w", err)
	}

	return candidateID.Milliseconds >= cutoff && compareStreamIDs(candidateID, firstID) >= 0 &&
		compareStreamIDs(candidateID, lastID) <= 0, nil
}

func parseStreamID(value string) (*streamID, error) {
	parts := strings.Split(value, "-")
	if len(parts) != 2 {
		return nil, fmt.Errorf("error invalid stream id %q", value)
	}

	milliseconds, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return nil, fmt.Errorf("error parsing stream milliseconds: %w", err)
	}
	sequence, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return nil, fmt.Errorf("error parsing stream sequence: %w", err)
	}
	if milliseconds < 0 || sequence < 0 {
		return nil, fmt.Errorf("error stream id must not be negative")
	}

	return &streamID{Milliseconds: milliseconds, Sequence: sequence}, nil
}

func compareStreamIDs(left *streamID, right *streamID) int {
	if left.Milliseconds < right.Milliseconds {
		return -1
	}
	if left.Milliseconds > right.Milliseconds {
		return 1
	}
	if left.Sequence < right.Sequence {
		return -1
	}
	if left.Sequence > right.Sequence {
		return 1
	}
	return 0
}

func waitForReplayRetry(ctx context.Context) bool {
	timer := time.NewTimer(replayRetryDelay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (r *eventStreams) key(topicName string) string {
	result := fmt.Sprintf("%s:events:%s", r.prefix, topicName)
	return result
}

func roomTopicName(roomID string) string {
	result := fmt.Sprintf("room:%s", roomID)
	return result
}

func remoteTopicName(remoteID string) string {
	result := fmt.Sprintf("remote:%s", remoteID)
	return result
}

const replayEventField = "event"
const initialStreamID = "0-0"
const replayBlockMilliseconds = 3000
const replayRetryDelay = time.Second
const roomEventSubscriptionBufferSize = 8

// Retention and delivery batch size are independent: retained snapshots can be large.
const replayReadBatchSize = 8
