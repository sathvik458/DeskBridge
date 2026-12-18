package httpapi

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/store"
)

// fakeClassworkStore mirrors the store rules handlers lean on: one attempt each, no
// answers after hand-in, questions locked once started, totals only when complete.
type fakeClassworkStore struct {
	mu        sync.Mutex
	items     map[string]store.Assessment
	questions map[string][]store.Question
	attempts  map[string]store.Attempt
	answers   map[string]map[string]store.Answer
	events    map[string][]store.AttemptEvent
	takers    []store.User
	claimed   map[string]bool
	marked    map[string]bool
	now       func() time.Time
}

func newFakeClassworkStore() *fakeClassworkStore {
	return &fakeClassworkStore{
		items: map[string]store.Assessment{}, questions: map[string][]store.Question{},
		attempts: map[string]store.Attempt{}, answers: map[string]map[string]store.Answer{},
		events: map[string][]store.AttemptEvent{}, claimed: map[string]bool{}, marked: map[string]bool{},
		takers: []store.User{{ID: studentID, DisplayName: "Student", Role: store.RoleStudent}},
		now:    func() time.Time { return fixedNow },
	}
}

func (f *fakeClassworkStore) CreateAssessment(_ context.Context, a store.Assessment, qs []store.Question) (store.Assessment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a.State = store.Draft
	a.CreatedAt, a.UpdatedAt = f.now(), f.now()
	f.items[a.ID] = a
	f.questions[a.ID] = slices.Clone(qs)
	return a, nil
}

func (f *fakeClassworkStore) UpdateAssessment(_ context.Context, a store.Assessment, qs []store.Question) (store.Assessment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	old, ok := f.items[a.ID]
	if !ok {
		return store.Assessment{}, store.ErrNotFound
	}
	if qs != nil {
		for _, t := range f.attempts {
			if t.AssessmentID == a.ID {
				return store.Assessment{}, store.ErrLocked
			}
		}
		f.questions[a.ID] = slices.Clone(qs)
	}
	a.State, a.PaperPath, a.PaperName, a.ReleasedAt, a.PublishedAt = old.State, old.PaperPath, old.PaperName, old.ReleasedAt, old.PublishedAt
	f.items[a.ID] = a
	return a, nil
}

func (f *fakeClassworkStore) Publish(_ context.Context, id string) (store.Assessment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.items[id]
	if !ok || a.State != store.Draft || a.DueAt == nil {
		return store.Assessment{}, store.ErrNotFound
	}
	now := f.now()
	a.State, a.PublishedAt = store.Published, &now
	f.items[id] = a
	return a, nil
}

func (f *fakeClassworkStore) ArchiveAssessment(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	a := f.items[id]
	now := f.now()
	a.ArchivedAt = &now
	f.items[id] = a
	return nil
}

func (f *fakeClassworkStore) ReleaseMarks(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	a := f.items[id]
	now := f.now()
	a.ReleasedAt = &now
	f.items[id] = a
	return nil
}

func (f *fakeClassworkStore) SetPaper(_ context.Context, id, path, name string) (*string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.items[id]
	if !ok {
		return nil, store.ErrNotFound
	}
	old := a.PaperPath
	a.PaperPath, a.PaperName = &path, &name
	f.items[id] = a
	return old, nil
}

func (f *fakeClassworkStore) Assessment(_ context.Context, id string) (store.Assessment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if a, ok := f.items[id]; ok {
		return a, nil
	}
	return store.Assessment{}, store.ErrNotFound
}

func (f *fakeClassworkStore) Questions(_ context.Context, id string) ([]store.Question, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := slices.Clone(f.questions[id])
	if out == nil {
		out = []store.Question{}
	}
	return out, nil
}

func (f *fakeClassworkStore) TutorClasswork(_ context.Context, tutorID string) ([]store.Tally, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []store.Tally{}
	for _, a := range f.items {
		if a.TutorID != tutorID || a.ArchivedAt != nil {
			continue
		}
		t := store.Tally{Assessment: a, Assigned: len(f.takers)}
		for _, at := range f.attempts {
			if at.AssessmentID == a.ID && at.SubmittedAt != nil {
				t.Submitted++
				if at.GradedAt == nil {
					t.ToMark++
				}
			}
		}
		out = append(out, t)
	}
	return out, nil
}

func (f *fakeClassworkStore) StudentClasswork(_ context.Context, studentID string) ([]store.Work, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []store.Work{}
	for _, a := range f.items {
		if a.State != store.Published || a.ArchivedAt != nil || !f.setFor(a, studentID) {
			continue
		}
		w := store.Work{Assessment: a}
		for _, t := range f.attempts {
			if t.AssessmentID == a.ID && t.StudentID == studentID {
				w.Attempt = &t
			}
		}
		out = append(out, w)
	}
	return out, nil
}

func (f *fakeClassworkStore) setFor(a store.Assessment, studentID string) bool {
	return a.Everyone || slices.Contains(a.Students, studentID)
}

func (f *fakeClassworkStore) SetFor(_ context.Context, id, studentID string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.items[id]
	return ok && f.setFor(a, studentID), nil
}

func (f *fakeClassworkStore) Takers(context.Context, string) ([]store.User, error) {
	return f.takers, nil
}

func (f *fakeClassworkStore) StartAttempt(_ context.Context, a store.Attempt) (store.Attempt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.attempts {
		if t.AssessmentID == a.AssessmentID && t.StudentID == a.StudentID {
			return t, nil
		}
	}
	a.StudentName = "Student"
	f.attempts[a.ID] = a
	return a, nil
}

func (f *fakeClassworkStore) AttemptFor(_ context.Context, id, studentID string) (store.Attempt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.attempts {
		if t.AssessmentID == id && t.StudentID == studentID {
			return t, nil
		}
	}
	return store.Attempt{}, store.ErrNotFound
}

func (f *fakeClassworkStore) AttemptByID(_ context.Context, id string) (store.Attempt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t, ok := f.attempts[id]; ok {
		return t, nil
	}
	return store.Attempt{}, store.ErrNotFound
}

func (f *fakeClassworkStore) Attempts(_ context.Context, id string) ([]store.Attempt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []store.Attempt{}
	for _, t := range f.attempts {
		if t.AssessmentID == id {
			out = append(out, t)
		}
	}
	return out, nil
}

func (f *fakeClassworkStore) SaveAnswer(_ context.Context, a store.Answer) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.attempts[a.AttemptID]
	if !ok {
		return store.ErrNotFound
	}
	if t.SubmittedAt != nil {
		return store.ErrHandedIn
	}
	if f.answers[a.AttemptID] == nil {
		f.answers[a.AttemptID] = map[string]store.Answer{}
	}
	old := f.answers[a.AttemptID][a.QuestionID]
	if a.FilePath == nil {
		a.FilePath, a.FileName, a.FileSize = old.FilePath, old.FileName, old.FileSize
	}
	f.answers[a.AttemptID][a.QuestionID] = a
	return nil
}

func (f *fakeClassworkStore) ReplaceFile(ctx context.Context, a store.Answer) (*string, error) {
	f.mu.Lock()
	old := f.answers[a.AttemptID][a.QuestionID].FilePath
	f.mu.Unlock()
	return old, f.SaveAnswer(ctx, a)
}

func (f *fakeClassworkStore) Answers(_ context.Context, id string) ([]store.Answer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []store.Answer{}
	for _, a := range f.answers[id] {
		out = append(out, a)
	}
	return out, nil
}

func (f *fakeClassworkStore) Submit(_ context.Context, id string, late, auto bool, marks map[string]*int) (store.Attempt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.attempts[id]
	if t.SubmittedAt != nil {
		return store.Attempt{}, store.ErrHandedIn
	}
	now := f.now()
	t.SubmittedAt, t.Late, t.Auto = &now, late, auto
	if f.answers[id] == nil {
		f.answers[id] = map[string]store.Answer{}
	}
	for qid, p := range marks {
		a := f.answers[id][qid]
		a.AttemptID, a.QuestionID, a.Points = id, qid, p
		f.answers[id][qid] = a
	}
	f.attempts[id] = f.settle(t)
	return f.attempts[id], nil
}

func (f *fakeClassworkStore) settle(t store.Attempt) store.Attempt {
	total := 0
	for _, a := range f.answers[t.ID] {
		if a.Points == nil {
			return t
		}
		total += *a.Points
	}
	now := f.now()
	t.Score, t.GradedAt = &total, &now
	return t
}

func (f *fakeClassworkStore) Unsubmit(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.attempts[id]
	if t.SubmittedAt == nil || f.marked[id] {
		return store.ErrHandedIn
	}
	t.SubmittedAt, t.Score, t.GradedAt, t.Late = nil, nil, nil, false
	f.attempts[id] = t
	for qid, a := range f.answers[id] {
		a.Points = nil
		f.answers[id][qid] = a
	}
	return nil
}

func (f *fakeClassworkStore) Grade(_ context.Context, id string, marks map[string]store.Given, feedback *string, finish bool) (store.Attempt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for qid, m := range marks {
		a, ok := f.answers[id][qid]
		if !ok {
			return store.Attempt{}, store.ErrNotFound
		}
		p := m.Points
		a.Points, a.Note = &p, m.Note
		f.answers[id][qid] = a
	}
	t := f.attempts[id]
	t.Feedback = feedback
	if finish {
		for _, a := range f.answers[id] {
			if a.Points == nil {
				return store.Attempt{}, store.ErrUnmarked
			}
		}
		t = f.settle(t)
		f.marked[id] = true
	} else {
		t.Score, t.GradedAt = nil, nil
		delete(f.marked, id)
	}
	f.attempts[id] = t
	return t, nil
}

func (f *fakeClassworkStore) Retake(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.attempts, id)
	delete(f.answers, id)
	return nil
}

func (f *fakeClassworkStore) LogEvent(_ context.Context, id, kind string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.attempts[id]
	if t.SubmittedAt != nil {
		return 0, store.ErrHandedIn
	}
	if kind == "left" || kind == "fullscreen_off" {
		t.Leaves++
	}
	f.attempts[id] = t
	f.events[id] = append(f.events[id], store.AttemptEvent{Kind: kind, At: f.now()})
	return t.Leaves, nil
}

func (f *fakeClassworkStore) Events(_ context.Context, id string) ([]store.AttemptEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.events[id]), nil
}

func (f *fakeClassworkStore) OverdueTests(_ context.Context, now time.Time) ([]store.Attempt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []store.Attempt{}
	for _, t := range f.attempts {
		if t.SubmittedAt == nil && f.items[t.AssessmentID].Kind == store.KindTest && t.DeadlineAt != nil && t.DeadlineAt.Before(now.Add(-30*time.Second)) {
			out = append(out, t)
		}
	}
	return out, nil
}

func (f *fakeClassworkStore) DueWithin(_ context.Context, now time.Time, within time.Duration, reminder string) ([]store.Assessment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []store.Assessment{}
	for _, a := range f.items {
		if a.State == store.Published && a.DueAt != nil && a.DueAt.After(now) && !a.DueAt.After(now.Add(within)) && !f.claimed[a.ID+reminder] {
			out = append(out, a)
		}
	}
	return out, nil
}

func (f *fakeClassworkStore) ClaimReminder(_ context.Context, id, reminder string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.claimed[id+reminder] {
		return false, nil
	}
	f.claimed[id+reminder] = true
	return true, nil
}

func (f *fakeClassworkStore) StillToHandIn(_ context.Context, id string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []string{}
	for _, u := range f.takers {
		done := false
		for _, t := range f.attempts {
			if t.AssessmentID == id && t.StudentID == u.ID && t.SubmittedAt != nil {
				done = true
			}
		}
		if !done {
			out = append(out, u.ID)
		}
	}
	return out, nil
}

func (f *fakeClassworkStore) WrittenAnswers(_ context.Context, id string) ([]store.WrittenAnswer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []store.WrittenAnswer{}
	for _, t := range f.attempts {
		if t.AssessmentID != id || t.SubmittedAt == nil {
			continue
		}
		for _, a := range f.answers[t.ID] {
			if a.Text != nil && *a.Text != "" {
				out = append(out, store.WrittenAnswer{StudentID: t.StudentID, StudentName: t.StudentName, QuestionID: a.QuestionID, Text: *a.Text})
			}
		}
	}
	return out, nil
}
