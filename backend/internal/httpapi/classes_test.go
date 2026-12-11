package httpapi

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/store"
)

type fakeClassStore struct {
	classes  map[string]store.Class
	sittings map[string]store.Sitting
	present  map[string]string // meeting/student -> how
	planned  int
	around   time.Time // where PlanAhead centres its window; fixedNow when zero
}

func newFakeClassStore() *fakeClassStore {
	return &fakeClassStore{classes: map[string]store.Class{}, sittings: map[string]store.Sitting{}, present: map[string]string{}}
}

func (f *fakeClassStore) CreateClass(_ context.Context, c store.Class) (store.Class, error) {
	f.classes[c.ID] = c
	return c, nil
}

func (f *fakeClassStore) UpdateClass(_ context.Context, c store.Class) (store.Class, error) {
	if _, ok := f.classes[c.ID]; !ok {
		return store.Class{}, store.ErrNotFound
	}
	f.classes[c.ID] = c
	return c, nil
}

func (f *fakeClassStore) ArchiveClass(_ context.Context, id string) error {
	c := f.classes[id]
	at := fixedNow
	c.ArchivedAt = &at
	f.classes[id] = c
	return nil
}

func (f *fakeClassStore) Class(_ context.Context, id string) (store.Class, error) {
	if c, ok := f.classes[id]; ok {
		return c, nil
	}
	return store.Class{}, store.ErrNotFound
}

func (f *fakeClassStore) Classes(_ context.Context, tutorID string) ([]store.Class, error) {
	out := []store.Class{}
	for _, c := range f.classes {
		if c.TutorID == tutorID && c.ArchivedAt == nil {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeClassStore) ClassesFor(_ context.Context, studentID string) ([]store.Class, error) {
	out := []store.Class{}
	for _, c := range f.classes {
		if c.Everyone || slices.Contains(c.Students, studentID) {
			out = append(out, c)
		}
	}
	return out, nil
}

// PlanAhead puts one meeting at the class's start on its first day, which is all the
// handlers need to see.
func (f *fakeClassStore) PlanAhead(_ context.Context, c store.Class, _ time.Time) (int, error) {
	f.planned++
	p, err := c.Plan()
	if err != nil {
		return 0, err
	}
	centre := f.around
	if centre.IsZero() {
		centre = fixedNow
	}
	slots, _ := p.Between(centre.Add(-24*time.Hour), centre.Add(14*24*time.Hour))
	for _, slot := range slots {
		id := c.ID + "-" + slot.Start.Format("0102")
		f.sittings[id] = store.Sitting{
			Meeting: store.Meeting{ID: id, ClassID: c.ID, StartsAt: slot.Start, EndsAt: slot.End},
			Title:   c.Title, TutorID: c.TutorID, JoinLink: c.JoinLink,
		}
	}
	return len(slots), nil
}

func (f *fakeClassStore) Sitting(_ context.Context, id, viewer string) (store.Sitting, error) {
	m, ok := f.sittings[id]
	if !ok {
		return store.Sitting{}, store.ErrNotFound
	}
	_, m.Attended = f.present[id+"/"+viewer]
	return m, nil
}

func (f *fakeClassStore) SittingsFor(_ context.Context, tutorID string, from, to time.Time) ([]store.Sitting, error) {
	out := []store.Sitting{}
	for _, m := range f.sittings {
		if m.TutorID == tutorID && !m.StartsAt.Before(from) && m.StartsAt.Before(to) {
			out = append(out, m)
		}
	}
	return byStart(out), nil
}

func (f *fakeClassStore) SittingsOf(_ context.Context, studentID string, from, to time.Time) ([]store.Sitting, error) {
	out := []store.Sitting{}
	for _, m := range f.sittings {
		if in, _ := f.Expects(context.Background(), m.ID, studentID); in && !m.StartsAt.Before(from) && m.StartsAt.Before(to) {
			_, m.Attended = f.present[m.ID+"/"+studentID]
			out = append(out, m)
		}
	}
	return byStart(out), nil
}

func byStart(list []store.Sitting) []store.Sitting {
	slices.SortFunc(list, func(a, b store.Sitting) int { return a.StartsAt.Compare(b.StartsAt) })
	return list
}

func (f *fakeClassStore) SetCancelled(_ context.Context, id string, cancelled bool) error {
	m := f.sittings[id]
	m.CancelledAt = nil
	if cancelled {
		at := fixedNow
		m.CancelledAt = &at
	}
	f.sittings[id] = m
	return nil
}

func (f *fakeClassStore) Register(_ context.Context, id string) ([]store.Seat, error) {
	how, ok := f.present[id+"/"+studentID]
	seat := store.Seat{StudentID: studentID, Name: "Student", Present: ok}
	if ok {
		seat.How = &how
	}
	return []store.Seat{seat}, nil
}

func (f *fakeClassStore) Attend(_ context.Context, id, student, how string) error {
	key := id + "/" + student
	if _, ok := f.present[key]; !ok {
		f.present[key] = how
	}
	return nil
}

func (f *fakeClassStore) Unattend(_ context.Context, id, student string) error {
	delete(f.present, id+"/"+student)
	return nil
}

func (f *fakeClassStore) Expects(_ context.Context, id, student string) (bool, error) {
	m, ok := f.sittings[id]
	if !ok {
		return false, store.ErrNotFound
	}
	c := f.classes[m.ClassID]
	return student == c.TutorID || c.Everyone || slices.Contains(c.Students, student), nil
}

func (f *fakeClassStore) Audience(_ context.Context, id string) ([]string, error) {
	m, ok := f.sittings[id]
	if !ok {
		return nil, store.ErrNotFound
	}
	return []string{m.TutorID, studentID}, nil
}

func newClassServer(t *testing.T) (*Server, *fakeClassStore, *fakeMessageStore) {
	t.Helper()

	s := newTestServer(t, time.Now())
	classes, messages := newFakeClassStore(), &fakeMessageStore{}
	s.classes, s.messages, s.materials = classes, messages, newFakeMaterialStore()
	s.now = func() time.Time { return fixedNow }

	return s, classes, messages
}

// fixedNow is Thursday 27 August 2026, 16:45 UTC, which is 22:15 in Kolkata.
const weekdayClass = `{"title":"Maths batch","days":[1,2,3,4,5],"starts_at":"16:00","minutes":90,
	"zone":"Asia/Kolkata","first_day":"2026-08-01","join_link":"https://meet.google.com/abc-defg-hij"}`

func TestAddingAClassPlansItAndTellsTheStudents(t *testing.T) {
	s, classes, messages := newClassServer(t)

	rec := fire(t, s, asTutor(http.MethodPost, "/api/classes", weekdayClass))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}

	got := readJSON[classOut](t, rec)
	if !got.Everyone || len(got.Days) != 5 || got.JoinLink == nil {
		t.Errorf("class = %+v", got)
	}
	if classes.planned != 1 || len(classes.sittings) == 0 {
		t.Error("the class was not planned ahead straight away")
	}
	if len(messages.messages) != 1 || !strings.Contains(messages.messages[0].Body, "Mon, Tue, Wed, Thu, Fri at 16:00") {
		t.Errorf("announcement = %+v", messages.messages)
	}
}

func TestBadClassesAreRefused(t *testing.T) {
	for name, body := range map[string]string{
		"no title":     `{"days":[1],"starts_at":"16:00","minutes":60,"zone":"UTC","first_day":"2026-09-01"}`,
		"bad zone":     `{"title":"x","days":[1],"starts_at":"16:00","minutes":60,"zone":"Mars/Base","first_day":"2026-09-01"}`,
		"bad clock":    `{"title":"x","days":[1],"starts_at":"4pm","minutes":60,"zone":"UTC","first_day":"2026-09-01"}`,
		"http link":    `{"title":"x","days":[1],"starts_at":"16:00","minutes":60,"zone":"UTC","first_day":"2026-09-01","join_link":"http://evil"}`,
		"bad day":      `{"title":"x","days":[8],"starts_at":"16:00","minutes":60,"zone":"UTC","first_day":"2026-09-01"}`,
		"stranger":     `{"title":"x","days":[1],"starts_at":"16:00","minutes":60,"zone":"UTC","first_day":"2026-09-01","students":["stranger"]}`,
		"three months": `{"title":"x","days":[1],"starts_at":"16:00","minutes":6000,"zone":"UTC","first_day":"2026-09-01"}`,
	} {
		t.Run(name, func(t *testing.T) {
			s, _, _ := newClassServer(t)
			if rec := fire(t, s, asTutor(http.MethodPost, "/api/classes", body)); rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400. body %s", rec.Code, rec.Body)
			}
		})
	}
}

func TestStudentsSeeClassesButNotTheLink(t *testing.T) {
	s, _, _ := newClassServer(t)
	fire(t, s, asTutor(http.MethodPost, "/api/classes", weekdayClass))

	rec := fire(t, s, asStudent(http.MethodGet, "/api/classes", ""))
	got := readJSON[[]classOut](t, rec)
	if len(got) != 1 || got[0].JoinLink != nil {
		t.Errorf("student classes = %+v, want one, without the link", got)
	}

	if rec := fire(t, s, asStudent(http.MethodPost, "/api/classes", weekdayClass)); rec.Code != http.StatusForbidden {
		t.Errorf("student adding a class: status = %d, want 403", rec.Code)
	}
}

// fixedNow (16:45 UTC) is inside a 16:30 UTC, 90-minute class, so it is live.
func liveClass(t *testing.T, s *Server, classes *fakeClassStore) string {
	t.Helper()

	rec := fire(t, s, asTutor(http.MethodPost, "/api/classes",
		`{"title":"Evening","days":[4],"starts_at":"16:30","minutes":90,"zone":"UTC","first_day":"2026-08-01","join_link":"https://zoom.us/j/1"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("adding a class: %d %s", rec.Code, rec.Body)
	}
	for id, m := range classes.sittings {
		if m.StartsAt.Equal(time.Date(2026, 8, 27, 16, 30, 0, 0, time.UTC)) {
			return id
		}
	}
	t.Fatal("no meeting today")
	return ""
}

func TestJoiningCountsTheStudentOnce(t *testing.T) {
	s, classes, _ := newClassServer(t)
	id := liveClass(t, s, classes)

	for range 2 {
		rec := fire(t, s, asStudent(http.MethodPost, "/api/meetings/"+id+"/join", ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("join status = %d, body %s", rec.Code, rec.Body)
		}
		if got := readJSON[map[string]string](t, rec); got["join_link"] != "https://zoom.us/j/1" {
			t.Errorf("join = %v, want the link", got)
		}
	}

	if classes.present[id+"/"+studentID] != store.AttendedJoined {
		t.Errorf("attendance = %v", classes.present)
	}

	rec := fire(t, s, asTutor(http.MethodGet, "/api/meetings/"+id, ""))
	got := readJSON[meetingOut](t, rec)
	if got.State != "live" || len(got.Register) != 1 || !got.Register[0].Present {
		t.Errorf("tutor's view = %+v", got)
	}
}

func TestJoinIsOnlyOpenAroundTheClass(t *testing.T) {
	s, classes, _ := newClassServer(t)
	id := liveClass(t, s, classes)

	s.now = func() time.Time { return fixedNow.Add(-time.Hour) }
	if rec := fire(t, s, asStudent(http.MethodPost, "/api/meetings/"+id+"/join", "")); rec.Code != http.StatusConflict {
		t.Errorf("an hour early: status = %d, want 409", rec.Code)
	}

	s.now = func() time.Time { return fixedNow.Add(2 * time.Hour) }
	if rec := fire(t, s, asStudent(http.MethodPost, "/api/meetings/"+id+"/join", "")); rec.Code != http.StatusConflict {
		t.Errorf("after the end: status = %d, want 409", rec.Code)
	}
}

func TestAStudentOutsideTheClassCannotSeeIt(t *testing.T) {
	s, classes, _ := newClassServer(t)

	fire(t, s, asTutor(http.MethodPost, "/api/students", `{"name":"Mira"}`))
	var mira string
	for id := range s.roster.(*fakeRosterStore).rows {
		if id != studentID {
			mira = id
		}
	}

	rec := fire(t, s, asTutor(http.MethodPost, "/api/classes",
		`{"title":"Just Mira","days":[4],"starts_at":"16:30","minutes":90,"zone":"UTC","first_day":"2026-08-01","students":["`+mira+`"]}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}

	for id := range classes.sittings {
		if rec := fire(t, s, asStudent(http.MethodGet, "/api/meetings/"+id, "")); rec.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404", rec.Code)
		}
	}
}

func TestTheTutorCanTickAndUntick(t *testing.T) {
	s, classes, _ := newClassServer(t)
	id := liveClass(t, s, classes)

	rec := fire(t, s, asTutor(http.MethodPost, "/api/meetings/"+id+"/attendance", `{"student_id":"default-student","present":true}`))
	if rec.Code != http.StatusNoContent || classes.present[id+"/"+studentID] != store.AttendedMarked {
		t.Fatalf("tick: status %d, attendance %v", rec.Code, classes.present)
	}

	fire(t, s, asTutor(http.MethodPost, "/api/meetings/"+id+"/attendance", `{"student_id":"default-student","present":false}`))
	if _, still := classes.present[id+"/"+studentID]; still {
		t.Error("unticking left the student present")
	}

	if rec := fire(t, s, asTutor(http.MethodPost, "/api/meetings/"+id+"/attendance", `{"student_id":"default-supporter","present":true}`)); rec.Code != http.StatusBadRequest {
		t.Errorf("ticking the tutor: status = %d, want 400", rec.Code)
	}
}

func TestCancellingTellsTheClass(t *testing.T) {
	s, classes, messages := newClassServer(t)
	id := liveClass(t, s, classes)
	before := len(messages.messages)

	rec := fire(t, s, asTutor(http.MethodPost, "/api/meetings/"+id+"/cancel", `{"cancelled":true}`))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if len(messages.messages) != before+1 || !strings.Contains(messages.messages[before].Body, "cancelled on Thu 27 Aug") {
		t.Errorf("messages = %+v", messages.messages[before:])
	}

	if rec := fire(t, s, asStudent(http.MethodPost, "/api/meetings/"+id+"/join", "")); rec.Code != http.StatusConflict {
		t.Errorf("joining a cancelled class: status = %d, want 409", rec.Code)
	}
}

func TestAcceptingATimeBooksAOneOff(t *testing.T) {
	s, classes, messages := newClassServer(t)

	when := fixedNow.Add(26 * time.Hour).Truncate(time.Hour)
	sendMessage(t, s, `{"kind":"timing_request","proposed_at":"`+when.Format(time.RFC3339)+`"}`)
	asked := messages.messages[0].ID

	rec := fire(t, s, asTutor(http.MethodPost, "/api/messages/"+asked+"/accept", `{"zone":"Asia/Kolkata","minutes":45}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}

	got := readJSON[classOut](t, rec)
	if got.Everyone || len(got.Students) != 1 || len(got.Days) != 0 || got.Minutes != 45 {
		t.Errorf("booked = %+v, want a one-off for the one student", got)
	}

	found := false
	for _, m := range classes.sittings {
		found = found || m.StartsAt.Equal(when)
	}
	if !found {
		t.Error("no meeting at the asked time")
	}

	plain := sendMessage(t, s, `{"body":"thanks"}`)
	if rec := fire(t, s, asTutor(http.MethodPost, "/api/messages/"+plain.ID+"/accept", `{"zone":"UTC"}`)); rec.Code != http.StatusNotFound {
		t.Errorf("accepting a plain message: status = %d, want 404", rec.Code)
	}
}

func TestStateFollowsTheClock(t *testing.T) {
	start := fixedNow
	m := store.Sitting{Meeting: store.Meeting{StartsAt: start, EndsAt: start.Add(time.Hour)}}

	for _, tc := range []struct {
		at   time.Time
		want string
	}{
		{start.Add(-time.Hour), "upcoming"},
		{start.Add(-5 * time.Minute), "soon"},
		{start, "live"},
		{start.Add(time.Hour), "over"},
	} {
		if got := stateOf(m, tc.at); got != tc.want {
			t.Errorf("at %s: %s, want %s", tc.at.Sub(start), got, tc.want)
		}
	}
}
