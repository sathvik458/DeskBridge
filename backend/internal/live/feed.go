// Package live carries server events out to whoever is watching.
package live

import (
	"log/slog"
	"slices"
	"sync"
	"time"
)

const (
	SessionStarted  = "session.started"
	SessionPaused   = "session.paused"
	SessionResumed  = "session.resumed"
	SessionEnded    = "session.ended"
	GoalChanged     = "goal.changed"
	MessageSent     = "message.sent"
	HelpRaised      = "help.raised"
	DeviceChanged   = "device.changed"
	FileAdded       = "file.added"
	FileRemoved     = "file.removed"
	BoardMarked     = "board.marked"
	FocusChanged    = "focus.changed"
	RosterChanged   = "roster.changed"
	ClassChanged    = "class.changed"
	ClassSoon       = "class.soon"
	ClassStarting   = "class.starting"
	Attended        = "class.attended"
	MaterialAdded   = "material.added"
	PaymentLogged   = "payment.logged"
	TimingAsked     = "timing.asked"
	ClassworkSet    = "classwork.set"
	ClassworkDue    = "classwork.due"
	ClassworkMarked = "classwork.marked"
	HandedIn        = "classwork.handed_in"
)

type Event struct {
	Kind string         `json:"kind"`
	At   time.Time      `json:"at"`
	Body map[string]any `json:"body,omitempty"`
}

const mailboxSize = 16

type watcher struct {
	who     string
	mailbox chan Event
	missed  int
}

type Feed struct {
	guard    sync.Mutex
	watchers map[int]*watcher
	nextTag  int
	closed   bool
	log      *slog.Logger
}

func NewFeed(log *slog.Logger) *Feed {
	return &Feed{
		watchers: make(map[int]*watcher),
		log:      log,
	}
}

// Watch returns a channel of events for one person and a function that stops the
// watch. The caller must call the stop function or the feed leaks a mailbox.
func (f *Feed) Watch(who string) (<-chan Event, func()) {
	f.guard.Lock()
	defer f.guard.Unlock()

	if f.closed {
		gone := make(chan Event)
		close(gone)
		return gone, func() {}
	}

	tag := f.nextTag
	f.nextTag++

	seat := &watcher{who: who, mailbox: make(chan Event, mailboxSize)}
	f.watchers[tag] = seat

	return seat.mailbox, func() { f.drop(tag) }
}

func (f *Feed) drop(tag int) {
	f.guard.Lock()
	defer f.guard.Unlock()

	seat, watching := f.watchers[tag]
	if !watching {
		return
	}

	delete(f.watchers, tag)
	close(seat.mailbox)

	if seat.missed > 0 {
		f.log.Warn("watcher fell behind", "missed", seat.missed)
	}
}

// Announce reaches everyone watching. It is only for things the whole class shares,
// like the whiteboard; anything about one student goes through AnnounceTo.
func (f *Feed) Announce(kind string, body map[string]any) {
	f.AnnounceTo(nil, kind, body)
}

// AnnounceTo reaches only the people named; nil means everyone. With many students
// on one server a broadcast would hand one student's help request to all the others.
//
// It is deliberately non-blocking. A browser that has stopped reading must never be
// able to stall a request handler, so a full mailbox drops the event and counts it
// instead. The dropped update is recovered by the client's next poll.
func (f *Feed) AnnounceTo(who []string, kind string, body map[string]any) {
	event := Event{Kind: kind, At: time.Now().UTC(), Body: body}

	f.guard.Lock()
	defer f.guard.Unlock()

	for _, seat := range f.watchers {
		if who != nil && !slices.Contains(who, seat.who) {
			continue
		}

		select {
		case seat.mailbox <- event:
		default:
			seat.missed++
		}
	}
}

func (f *Feed) Watching() int {
	f.guard.Lock()
	defer f.guard.Unlock()

	return len(f.watchers)
}

// Close ends every watch. A graceful shutdown waits for handlers to return, and a
// live stream never returns by itself, so without this one open tab made every
// shutdown sit out the whole grace period and then fail.
func (f *Feed) Close() {
	f.guard.Lock()
	defer f.guard.Unlock()

	f.closed = true

	for tag, seat := range f.watchers {
		delete(f.watchers, tag)
		close(seat.mailbox)
	}
}
