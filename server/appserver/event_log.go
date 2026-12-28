package appserver

import (
	"errors"
	"slices"
	"sync"
)

var errReplayGap = errors.New("requested event cursor is no longer buffered")

// Keep only the latest admission failures, independently of the much busier
// SSE ring. Never retain prompt text or infer a rejection from a late error.
const maxRejectedPromptTurns = 256

type eventLog struct {
	rejectedPromptTurns []string
	mu                  sync.Mutex
	capacity            int
	nextID              uint64
	events              []WireEvent
	subscribers         map[chan WireEvent]struct{}
	closed              bool
}

func newEventLog(capacity int) *eventLog {
	if capacity <= 0 {
		capacity = defaultEventBuffer
	}
	return &eventLog{
		capacity:    capacity,
		nextID:      1,
		events:      make([]WireEvent, 0, capacity),
		subscribers: make(map[chan WireEvent]struct{}),
	}
}

func (l *eventLog) publish(event WireEvent) (WireEvent, bool) {
	return l.publishWithAdmission(event, false)
}

func (l *eventLog) publishWithAdmission(event WireEvent, promptRejected bool) (WireEvent, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return WireEvent{}, false
	}
	// Publish the receipt and the cursor under the same lock. A client may
	// reuse a turn ID, so a new admission invalidates its previous outcome.
	if event.Type == "turn.accepted" || promptRejected {
		if i := slices.Index(l.rejectedPromptTurns, event.TurnID); i >= 0 {
			l.rejectedPromptTurns = slices.Delete(l.rejectedPromptTurns, i, i+1)
		}
		if promptRejected {
			if len(l.rejectedPromptTurns) == maxRejectedPromptTurns {
				l.rejectedPromptTurns = slices.Delete(l.rejectedPromptTurns, 0, 1)
			}
			l.rejectedPromptTurns = append(l.rejectedPromptTurns, event.TurnID)
		}
	}
	event.ID = l.nextID
	l.nextID++
	l.events = append(l.events, event)
	if len(l.events) > l.capacity {
		copy(l.events, l.events[len(l.events)-l.capacity:])
		l.events = l.events[:l.capacity]
	}
	for subscriber := range l.subscribers {
		select {
		case subscriber <- event:
		default:
			// A slow client reconnects from the bounded replay ring. Disconnecting
			// it keeps the engine event pump non-blocking without losing authority.
			delete(l.subscribers, subscriber)
			close(subscriber)
		}
	}
	return event, true
}

func (l *eventLog) subscribe(after uint64) ([]WireEvent, <-chan WireEvent, func(), ReplayGap, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	latest := l.nextID - 1
	earliest := latest + 1
	if len(l.events) > 0 {
		earliest = l.events[0].ID
	}
	// Zero asks for the stream from the beginning. A retained suffix cannot
	// substitute for its missing prefix, even on the very first connection.
	if after > latest || after < earliest-1 {
		return nil, nil, nil, ReplayGap{Earliest: earliest, Latest: latest}, errReplayGap
	}
	replay := make([]WireEvent, 0, len(l.events))
	for _, event := range l.events {
		if event.ID > after {
			replay = append(replay, event)
		}
	}
	if l.closed {
		closed := make(chan WireEvent)
		close(closed)
		return replay, closed, func() {}, ReplayGap{}, nil
	}
	ch := make(chan WireEvent, 128)
	l.subscribers[ch] = struct{}{}
	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			l.mu.Lock()
			if _, ok := l.subscribers[ch]; ok {
				delete(l.subscribers, ch)
				close(ch)
			}
			l.mu.Unlock()
		})
	}
	return replay, ch, unsubscribe, ReplayGap{}, nil
}

func (l *eventLog) latestCursor() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.nextID - 1
}

func (l *eventLog) snapshotCursor() (uint64, []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.nextID - 1, slices.Clone(l.rejectedPromptTurns)
}

func (l *eventLog) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	l.closed = true
	for subscriber := range l.subscribers {
		close(subscriber)
		delete(l.subscribers, subscriber)
	}
}
