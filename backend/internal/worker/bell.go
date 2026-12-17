package worker

import (
	"context"
	"log/slog"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/live"
	"github.com/sathvik458/deskbridge/backend/internal/store"
)

type classBook interface {
	OpenClasses(ctx context.Context) ([]store.Class, error)
	PlanAhead(ctx context.Context, c store.Class, until time.Time) (int, error)
	DueForWarning(ctx context.Context, now time.Time, lead time.Duration) ([]store.Sitting, error)
	DueForOpening(ctx context.Context, now time.Time) ([]store.Sitting, error)
	Claim(ctx context.Context, meetingID, which string) (bool, error)
	Audience(ctx context.Context, meetingID string) ([]string, error)
	StaleRecordings(ctx context.Context, before time.Time) ([]store.Material, error)
	FinishRecording(ctx context.Context, id string) (store.Material, error)
	RemoveMaterial(ctx context.Context, id string) (store.Material, error)
}

// Ringer is the server's Broadcast: a live event plus a notice for each person.
type Ringer interface {
	Broadcast(ctx context.Context, actor string, to []string, kind string, body map[string]any)
}

const (
	planHorizon = 14 * 24 * time.Hour
	planEvery   = 30 * time.Minute
	warnLead    = 5 * time.Minute
	// A recording that has had no piece for this long has lost its tab. What did
	// arrive is still worth keeping.
	recordingIdle = 10 * time.Minute
)

// Bell is the class timetable's clock. It keeps two weeks of meetings written out
// ahead, and rings everyone in a class five minutes before and again at the start.
type Bell struct {
	chores   []func(context.Context, time.Time)
	book     classBook
	ring     Ringer
	log      *slog.Logger
	every    time.Duration
	now      func() time.Time
	lastPlan time.Time
}

func NewBell(book classBook, ring Ringer, log *slog.Logger, every time.Duration) *Bell {
	return &Bell{book: book, ring: ring, log: log, every: every, now: time.Now}
}

// AlsoDo adds a job to every tick, for modules with their own clock to watch,
// like classwork deadlines.
func (b *Bell) AlsoDo(chore func(context.Context, time.Time)) {
	b.chores = append(b.chores, chore)
}

func (b *Bell) Run(ctx context.Context) {
	ticker := time.NewTicker(b.every)
	defer ticker.Stop()

	b.log.Info("class bell started", "every", b.every.String())
	b.Tick(ctx)

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			b.Tick(ctx)
		}
	}
}

func (b *Bell) Tick(ctx context.Context) {
	now := b.now()

	if now.Sub(b.lastPlan) >= planEvery {
		b.planAhead(ctx, now)
		b.closeAbandoned(ctx, now)
		b.lastPlan = now
	}

	soon, err := b.book.DueForWarning(ctx, now, warnLead)
	if err != nil {
		b.log.Error("finding classes about to start", "error", err)
	}
	for _, m := range soon {
		b.ringOnce(ctx, m, "warned", live.ClassSoon)
	}

	for _, chore := range b.chores {
		chore(ctx, now)
	}

	started, err := b.book.DueForOpening(ctx, now)
	if err != nil {
		b.log.Error("finding classes that have started", "error", err)
	}
	for _, m := range started {
		b.ringOnce(ctx, m, "opened", live.ClassStarting)
	}
}

func (b *Bell) planAhead(ctx context.Context, now time.Time) {
	classes, err := b.book.OpenClasses(ctx)
	if err != nil {
		b.log.Error("reading classes to plan", "error", err)
		return
	}

	added := 0
	for _, c := range classes {
		n, err := b.book.PlanAhead(ctx, c, now.Add(planHorizon))
		if err != nil {
			// One broken class should not stop the others from being planned.
			b.log.Error("planning a class", "class_id", c.ID, "error", err)
			continue
		}
		added += n
	}

	if added > 0 {
		b.log.Info("planned meetings", "added", added)
	}
}

func (b *Bell) ringOnce(ctx context.Context, m store.Sitting, which, kind string) {
	mine, err := b.book.Claim(ctx, m.ID, which)
	if err != nil {
		b.log.Error("claiming a reminder", "meeting_id", m.ID, "error", err)
		return
	}
	if !mine {
		return
	}

	people, err := b.book.Audience(ctx, m.ID)
	if err != nil {
		b.log.Error("working out who to remind", "meeting_id", m.ID, "error", err)
		return
	}

	b.ring.Broadcast(ctx, "", people, kind, map[string]any{
		"meeting_id": m.ID,
		"class_id":   m.ClassID,
		"name":       m.Title,
		"starts_at":  m.StartsAt.Format(time.RFC3339),
	})
}

func (b *Bell) closeAbandoned(ctx context.Context, now time.Time) {
	stale, err := b.book.StaleRecordings(ctx, now.Add(-recordingIdle))
	if err != nil {
		b.log.Error("finding abandoned recordings", "error", err)
		return
	}

	for _, m := range stale {
		// An empty one goes; its blank file is picked up by the orphan sweep.
		if m.SizeBytes == 0 {
			if _, err := b.book.RemoveMaterial(ctx, m.ID); err != nil {
				b.log.Error("dropping an empty recording", "material_id", m.ID, "error", err)
			}
			continue
		}

		if _, err := b.book.FinishRecording(ctx, m.ID); err != nil {
			b.log.Error("closing an abandoned recording", "material_id", m.ID, "error", err)
			continue
		}
		b.log.Info("closed an abandoned recording", "material_id", m.ID, "bytes", m.SizeBytes)

		if people, err := b.book.Audience(ctx, m.MeetingID); err == nil {
			b.ring.Broadcast(ctx, "", people, live.MaterialAdded,
				map[string]any{"material_id": m.ID, "meeting_id": m.MeetingID, "name": m.Title, "kind": m.Kind})
		}
	}
}
