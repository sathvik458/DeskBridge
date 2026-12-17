package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/live"
	"github.com/sathvik458/deskbridge/backend/internal/store"
)

type fakeBook struct {
	stale   []store.Material
	closed  []string
	dropped []string
	classes []store.Class
	planned []string
	soon    []store.Sitting
	started []store.Sitting
	claimed map[string]bool
	planErr error
}

func (f *fakeBook) OpenClasses(context.Context) ([]store.Class, error) { return f.classes, nil }

func (f *fakeBook) PlanAhead(_ context.Context, c store.Class, _ time.Time) (int, error) {
	if f.planErr != nil && c.ID == "broken" {
		return 0, f.planErr
	}
	f.planned = append(f.planned, c.ID)
	return 1, nil
}

func (f *fakeBook) DueForWarning(context.Context, time.Time, time.Duration) ([]store.Sitting, error) {
	return f.soon, nil
}

func (f *fakeBook) DueForOpening(context.Context, time.Time) ([]store.Sitting, error) {
	return f.started, nil
}

func (f *fakeBook) Claim(_ context.Context, id, which string) (bool, error) {
	key := id + "/" + which
	if f.claimed[key] {
		return false, nil
	}
	f.claimed[key] = true
	return true, nil
}

func (f *fakeBook) Audience(context.Context, string) ([]string, error) {
	return []string{"tutor", "aarav", "mira"}, nil
}

func (f *fakeBook) StaleRecordings(context.Context, time.Time) ([]store.Material, error) {
	return f.stale, nil
}

func (f *fakeBook) FinishRecording(_ context.Context, id string) (store.Material, error) {
	f.closed = append(f.closed, id)
	return store.Material{ID: id}, nil
}

func (f *fakeBook) RemoveMaterial(_ context.Context, id string) (store.Material, error) {
	f.dropped = append(f.dropped, id)
	return store.Material{ID: id}, nil
}

type ring struct {
	kind string
	to   []string
	body map[string]any
}

type fakeRinger struct {
	mu    sync.Mutex
	rings []ring
}

func (f *fakeRinger) Broadcast(_ context.Context, _ string, to []string, kind string, body map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rings = append(f.rings, ring{kind, to, body})
}

func newBell(book *fakeBook, r *fakeRinger) *Bell {
	b := NewBell(book, r, slog.New(slog.NewTextHandler(io.Discard, nil)), time.Minute)
	b.now = func() time.Time { return time.Date(2026, 9, 7, 10, 26, 0, 0, time.UTC) }
	return b
}

func TestTheBellRingsOncePerReminder(t *testing.T) {
	sitting := store.Sitting{Meeting: store.Meeting{ID: "m1", ClassID: "c1"}, Title: "Maths"}
	book := &fakeBook{soon: []store.Sitting{sitting}, claimed: map[string]bool{}}
	r := &fakeRinger{}
	b := newBell(book, r)

	b.Tick(context.Background())
	b.Tick(context.Background())

	if len(r.rings) != 1 {
		t.Fatalf("rang %d times, want once", len(r.rings))
	}
	if r.rings[0].kind != live.ClassSoon || r.rings[0].body["name"] != "Maths" || len(r.rings[0].to) != 3 {
		t.Errorf("ring = %+v", r.rings[0])
	}

	book.soon, book.started = nil, []store.Sitting{sitting}
	b.Tick(context.Background())

	if len(r.rings) != 2 || r.rings[1].kind != live.ClassStarting {
		t.Errorf("rings = %+v, want the start bell second", r.rings)
	}
}

func TestPlanningRunsEveryHalfHourNotEveryTick(t *testing.T) {
	book := &fakeBook{classes: []store.Class{{ID: "c1"}}, claimed: map[string]bool{}}
	b := newBell(book, &fakeRinger{})

	b.Tick(context.Background())
	b.Tick(context.Background())
	if len(book.planned) != 1 {
		t.Errorf("planned %d times in one minute, want once", len(book.planned))
	}

	later := b.now().Add(31 * time.Minute)
	b.now = func() time.Time { return later }
	b.Tick(context.Background())
	if len(book.planned) != 2 {
		t.Errorf("planned %d times, want a second pass after half an hour", len(book.planned))
	}
}

func TestOneBrokenClassDoesNotStopTheRest(t *testing.T) {
	book := &fakeBook{
		classes: []store.Class{{ID: "broken"}, {ID: "fine"}},
		claimed: map[string]bool{},
		planErr: errors.New("bad zone"),
	}
	newBell(book, &fakeRinger{}).Tick(context.Background())

	if len(book.planned) != 1 || book.planned[0] != "fine" {
		t.Errorf("planned = %v, want the good class planned anyway", book.planned)
	}
}

func TestAbandonedRecordingsAreClosedNotLost(t *testing.T) {
	book := &fakeBook{
		claimed: map[string]bool{},
		stale: []store.Material{
			{ID: "half", MeetingID: "m1", Title: "Maths", SizeBytes: 4 << 20},
			{ID: "empty", MeetingID: "m1"},
		},
	}
	r := &fakeRinger{}
	newBell(book, r).Tick(context.Background())

	if len(book.closed) != 1 || book.closed[0] != "half" {
		t.Errorf("closed = %v, want the one with something in it", book.closed)
	}
	if len(book.dropped) != 1 || book.dropped[0] != "empty" {
		t.Errorf("dropped = %v, want the empty one", book.dropped)
	}
	if len(r.rings) != 1 || r.rings[0].kind != live.MaterialAdded {
		t.Errorf("rings = %+v, want the class told about the saved recording", r.rings)
	}
}

func TestChoresRunOnEveryTick(t *testing.T) {
	ran := 0
	b := newBell(&fakeBook{claimed: map[string]bool{}}, &fakeRinger{})
	b.AlsoDo(func(context.Context, time.Time) { ran++ })

	b.Tick(context.Background())
	b.Tick(context.Background())
	if ran != 2 {
		t.Errorf("chore ran %d times, want 2", ran)
	}
}
