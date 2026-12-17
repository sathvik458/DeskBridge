package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/live"
	"github.com/sathvik458/deskbridge/backend/internal/marking"
	"github.com/sathvik458/deskbridge/backend/internal/store"
)

const (
	maxQuestions  = 200
	maxPrompt     = 4000
	maxChoices    = 10
	maxAnswerText = 20000
)

var questionKinds = []string{marking.Choice, marking.Multi, marking.Short, marking.Long, marking.File}

type questionIn struct {
	Kind     string   `json:"kind"`
	Prompt   string   `json:"prompt"`
	Choices  []string `json:"choices"`
	Correct  []int    `json:"correct"`
	Accepted []string `json:"accepted"`
	Points   int      `json:"points"`
}

type assessmentIn struct {
	Kind         string        `json:"kind"`
	Title        string        `json:"title"`
	Instructions string        `json:"instructions"`
	OpensAt      *time.Time    `json:"opens_at"`
	DueAt        *time.Time    `json:"due_at"`
	LateUntil    *time.Time    `json:"late_until"`
	Minutes      int           `json:"minutes"`
	Students     []string      `json:"students"`
	Shuffle      bool          `json:"shuffle"`
	Results      string        `json:"results"`
	MaxLeaves    int           `json:"max_leaves"`
	Questions    *[]questionIn `json:"questions"`
}

func (in assessmentIn) toAssessment(id, tutorID string) (store.Assessment, []store.Question, error) {
	a := store.Assessment{
		ID: id, TutorID: tutorID, Kind: in.Kind, Title: strings.TrimSpace(in.Title),
		Instructions: strings.TrimSpace(in.Instructions), OpensAt: in.OpensAt, DueAt: in.DueAt,
		LateUntil: in.LateUntil, Minutes: in.Minutes, Everyone: len(in.Students) == 0, Students: in.Students,
		Shuffle: in.Shuffle, Results: in.Results, MaxLeaves: in.MaxLeaves,
	}
	if a.Results == "" {
		a.Results = marking.AfterDue
	}

	switch {
	case a.Kind != store.KindAssignment && a.Kind != store.KindTest:
		return a, nil, errors.New("choose assignment or test")
	case a.Title == "" || len([]rune(a.Title)) > 120:
		return a, nil, errors.New("give it a title of up to 120 characters")
	case len(a.Instructions) > 20000:
		return a, nil, errors.New("the instructions are too long")
	case !slices.Contains([]string{marking.OnSubmit, marking.AfterDue, marking.Manual}, a.Results):
		return a, nil, errors.New("results show on_submit, after_due or manual")
	case a.Minutes < 0 || a.Minutes > 600:
		return a, nil, errors.New("a time limit is up to 10 hours")
	case a.MaxLeaves < 0 || a.MaxLeaves > 50:
		return a, nil, errors.New("allow between 0 and 50 tab switches")
	case a.Kind == store.KindTest && a.LateUntil != nil:
		return a, nil, errors.New("tests have no late window; move the due time instead")
	case a.LateUntil != nil && (a.DueAt == nil || a.LateUntil.Before(*a.DueAt)):
		return a, nil, errors.New("late hand-ins have to close after the due time")
	case a.OpensAt != nil && a.DueAt != nil && !a.OpensAt.Before(*a.DueAt):
		return a, nil, errors.New("it has to open before it is due")
	}

	if in.Questions == nil {
		return a, nil, nil
	}
	if len(*in.Questions) > maxQuestions {
		return a, nil, errors.New("up to 200 questions")
	}

	qs := make([]store.Question, 0, len(*in.Questions))
	for i, q := range *in.Questions {
		sq, err := q.toQuestion()
		if err != nil {
			return a, nil, fmt.Errorf("question %d: %w", i+1, err)
		}
		qs = append(qs, sq)
	}
	return a, qs, nil
}

func (q questionIn) toQuestion() (store.Question, error) {
	out := store.Question{ID: newID(), Kind: q.Kind, Prompt: strings.TrimSpace(q.Prompt), Points: q.Points}

	switch {
	case !slices.Contains(questionKinds, q.Kind):
		return out, errors.New("unknown question type")
	case out.Prompt == "" || len(out.Prompt) > maxPrompt:
		return out, errors.New("write the question, up to 4000 characters")
	case q.Points < 0 || q.Points > 1000:
		return out, errors.New("points go from 0 to 1000")
	}

	if q.Kind == marking.Choice || q.Kind == marking.Multi {
		if len(q.Choices) < 2 || len(q.Choices) > maxChoices {
			return out, errors.New("give 2 to 10 choices")
		}
		for _, c := range q.Choices {
			c = strings.TrimSpace(c)
			if c == "" || len(c) > 500 {
				return out, errors.New("every choice needs text, up to 500 characters")
			}
			out.Choices = append(out.Choices, c)
		}
		picks := slices.Clone(q.Correct)
		slices.Sort(picks)
		picks = slices.Compact(picks)
		for _, p := range picks {
			if p < 0 || p >= len(out.Choices) {
				return out, errors.New("a correct answer points at a choice that isn't there")
			}
		}
		if q.Kind == marking.Choice && len(picks) != 1 {
			return out, errors.New("mark exactly one correct choice")
		}
		if q.Kind == marking.Multi && len(picks) == 0 {
			return out, errors.New("mark at least one correct choice")
		}
		out.Picks = picks
	}

	if q.Kind == marking.Short {
		if len(q.Accepted) > 20 {
			return out, errors.New("up to 20 accepted answers")
		}
		for _, a := range q.Accepted {
			if a = strings.TrimSpace(a); a != "" {
				if len(a) > 200 {
					return out, errors.New("accepted answers are up to 200 characters")
				}
				out.Accepted = append(out.Accepted, a)
			}
		}
	}
	return out, nil
}

type questionOut struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Prompt   string   `json:"prompt"`
	Choices  []string `json:"choices"`
	Correct  []int    `json:"correct,omitempty"`
	Accepted []string `json:"accepted,omitempty"`
	Points   int      `json:"points"`
}

// dressQuestions leaves the answer key out unless keys is true. Getting this wrong
// would hand every student the answers, so it is decided in one place.
func dressQuestions(qs []store.Question, keys bool) []questionOut {
	out := make([]questionOut, 0, len(qs))
	for _, q := range qs {
		row := questionOut{ID: q.ID, Kind: q.Kind, Prompt: q.Prompt, Choices: q.Choices, Points: q.Points}
		if row.Choices == nil {
			row.Choices = []string{}
		}
		if keys {
			row.Correct, row.Accepted = q.Picks, q.Accepted
		}
		out = append(out, row)
	}
	return out
}

type assessmentOut struct {
	ID           string        `json:"id"`
	Kind         string        `json:"kind"`
	State        string        `json:"state"`
	Title        string        `json:"title"`
	Instructions string        `json:"instructions"`
	OpensAt      *string       `json:"opens_at"`
	DueAt        *string       `json:"due_at"`
	LateUntil    *string       `json:"late_until"`
	ClosesAt     *string       `json:"closes_at"`
	Minutes      int           `json:"minutes"`
	Everyone     bool          `json:"everyone"`
	Students     []string      `json:"students,omitempty"`
	Shuffle      bool          `json:"shuffle"`
	Results      string        `json:"results"`
	MaxLeaves    int           `json:"max_leaves"`
	Paper        *string       `json:"paper"`
	Released     bool          `json:"released"`
	Points       int           `json:"points"`
	Questions    []questionOut `json:"questions,omitempty"`

	Assigned  *int `json:"assigned,omitempty"`
	Submitted *int `json:"submitted,omitempty"`
	ToMark    *int `json:"to_mark,omitempty"`

	Status  string      `json:"status,omitempty"`
	Attempt *attemptOut `json:"attempt,omitempty"`
}

func stamp(t *time.Time) *string {
	if t == nil {
		return nil
	}
	v := t.Format(time.RFC3339)
	return &v
}

func dressAssessment(a store.Assessment, points int) assessmentOut {
	out := assessmentOut{
		ID: a.ID, Kind: a.Kind, State: a.State, Title: a.Title, Instructions: a.Instructions,
		OpensAt: stamp(a.OpensAt), DueAt: stamp(a.DueAt), LateUntil: stamp(a.LateUntil),
		Minutes: a.Minutes, Everyone: a.Everyone, Students: a.Students, Shuffle: a.Shuffle,
		Results: a.Results, MaxLeaves: a.MaxLeaves, Paper: a.PaperName, Released: a.ReleasedAt != nil, Points: points,
	}
	if a.DueAt != nil {
		closes := a.Window().Closes()
		out.ClosesAt = stamp(&closes)
	}
	return out
}

type answerOut struct {
	QuestionID string  `json:"question_id"`
	Picked     []int   `json:"picked"`
	Text       *string `json:"text"`
	File       *string `json:"file"`
	FileSize   int64   `json:"file_size,omitempty"`
	Points     *int    `json:"points,omitempty"`
	Note       *string `json:"note,omitempty"`
}

type eventOut struct {
	Kind string `json:"kind"`
	At   string `json:"at"`
}

type attemptOut struct {
	ID          string      `json:"id"`
	StudentID   string      `json:"student_id"`
	StudentName string      `json:"student_name"`
	StartedAt   string      `json:"started_at"`
	DeadlineAt  *string     `json:"deadline_at"`
	SubmittedAt *string     `json:"submitted_at"`
	Late        bool        `json:"late"`
	Auto        bool        `json:"auto"`
	Leaves      int         `json:"leaves"`
	Score       *int        `json:"score"`
	Graded      bool        `json:"graded"`
	Feedback    *string     `json:"feedback"`
	ServerTime  string      `json:"server_time"`
	Answers     []answerOut `json:"answers,omitempty"`
	Events      []eventOut  `json:"events,omitempty"`
}

// dressAttempt hides the score and per-answer marks unless showMarks: a student
// sees their mark only when the assessment's results policy allows it.
func (s *Server) dressAttempt(t store.Attempt, answers []store.Answer, showMarks bool) attemptOut {
	out := attemptOut{
		ID: t.ID, StudentID: t.StudentID, StudentName: t.StudentName, StartedAt: t.StartedAt.Format(time.RFC3339),
		DeadlineAt: stamp(t.DeadlineAt), SubmittedAt: stamp(t.SubmittedAt), Late: t.Late, Auto: t.Auto,
		Leaves: t.Leaves, Graded: t.GradedAt != nil, ServerTime: s.now().Format(time.RFC3339),
	}
	if showMarks {
		out.Score, out.Feedback = t.Score, t.Feedback
	}
	for _, a := range answers {
		row := answerOut{QuestionID: a.QuestionID, Picked: a.Picked, Text: a.Text, File: a.FileName, FileSize: a.FileSize}
		if showMarks {
			row.Points, row.Note = a.Points, a.Note
		}
		out.Answers = append(out.Answers, row)
	}
	return out
}

// status is the one word on a student's classwork card, Google Classroom style.
func status(a store.Assessment, t *store.Attempt, now time.Time, showMark bool) string {
	closes := a.Window().Closes()
	switch {
	case t == nil && now.Before(closes):
		return "assigned"
	case t == nil:
		return "missing"
	case t.SubmittedAt == nil && a.Kind == store.KindTest && t.DeadlineAt != nil && now.Before(t.DeadlineAt.Add(marking.Grace)):
		return "in_progress"
	case t.SubmittedAt == nil && a.Kind == store.KindAssignment && now.Before(closes):
		return "in_progress"
	case t.SubmittedAt == nil:
		return "missing"
	case showMark:
		return "graded"
	}
	return "turned_in"
}

func (s *Server) showMark(a store.Assessment, t *store.Attempt) bool {
	if t == nil || a.DueAt == nil {
		return false
	}
	return marking.ShowMark(a.Results, s.now(), a.Window().Closes(), a.ReleasedAt != nil, t.GradedAt != nil)
}

func (s *Server) handleClasswork(w http.ResponseWriter, r *http.Request) {
	me := userOf(r)

	if me.Role == store.RoleTutor {
		list, err := s.classwork.TutorClasswork(r.Context(), me.ID)
		if err != nil {
			s.log.Error("listing classwork", "error", err)
			s.writeError(w, http.StatusInternalServerError, "could not list classwork")
			return
		}
		out := make([]assessmentOut, 0, len(list))
		for _, t := range list {
			row := dressAssessment(t.Assessment, t.Points)
			row.Assigned, row.Submitted, row.ToMark = &t.Assigned, &t.Submitted, &t.ToMark
			out = append(out, row)
		}
		s.writeJSON(w, http.StatusOK, out)
		return
	}

	list, err := s.classwork.StudentClasswork(r.Context(), me.ID)
	if err != nil {
		s.log.Error("listing classwork", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not list classwork")
		return
	}

	now := s.now()
	out := make([]assessmentOut, 0, len(list))
	for _, w := range list {
		w.Attempt = s.closeIfOverdue(r, w.Assessment, w.Attempt)
		show := s.showMark(w.Assessment, w.Attempt)
		row := dressAssessment(w.Assessment, w.Points)
		row.Students = nil
		row.Status = status(w.Assessment, w.Attempt, now, show)
		if w.Attempt != nil {
			t := s.dressAttempt(*w.Attempt, nil, show)
			row.Attempt = &t
		}
		out = append(out, row)
	}
	s.writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAddAssessment(w http.ResponseWriter, r *http.Request) {
	var in assessmentIn
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	a, qs, err := in.toAssessment(newID(), userOf(r).ID)
	if err == nil {
		err = s.checkPicked(r, a.Students)
	}
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	saved, err := s.classwork.CreateAssessment(r.Context(), a, qs)
	if err != nil {
		s.log.Error("creating an assessment", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not save it")
		return
	}

	s.writeTutorView(w, r, saved, http.StatusCreated)
}

func (s *Server) handleEditAssessment(w http.ResponseWriter, r *http.Request) {
	old, ok := s.ownAssessment(w, r)
	if !ok {
		return
	}

	var in assessmentIn
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	a, qs, err := in.toAssessment(old.ID, old.TutorID)
	if err == nil {
		err = s.checkPicked(r, a.Students)
	}
	if err == nil && old.State == store.Published && a.DueAt == nil {
		err = errors.New("published work needs a due time")
	}
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	saved, err := s.classwork.UpdateAssessment(r.Context(), a, qs)
	if errors.Is(err, store.ErrLocked) {
		s.writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		s.log.Error("updating an assessment", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not save it")
		return
	}

	if old.State == store.Published && !sameTime(old.DueAt, saved.DueAt) {
		s.postToTakers(r, saved, saved.Title+" is now due "+when(r, saved.DueAt))
	}
	s.writeTutorView(w, r, saved, http.StatusOK)
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

func (s *Server) handlePublish(w http.ResponseWriter, r *http.Request) {
	a, ok := s.ownAssessment(w, r)
	if !ok {
		return
	}

	qs, err := s.classwork.Questions(r.Context(), a.ID)
	if err != nil {
		s.log.Error("reading questions", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not publish")
		return
	}

	switch {
	case a.State == store.Published:
		s.writeError(w, http.StatusConflict, "already published")
		return
	case a.DueAt == nil || !a.DueAt.After(s.now()):
		s.writeError(w, http.StatusBadRequest, "set a due time in the future first")
		return
	case len(qs) == 0 && a.PaperPath == nil:
		s.writeError(w, http.StatusBadRequest, "add a question or a question paper first")
		return
	}

	saved, err := s.classwork.Publish(r.Context(), a.ID)
	if err != nil {
		s.log.Error("publishing", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not publish")
		return
	}

	kind := "assignment"
	if saved.Kind == store.KindTest {
		kind = "test"
	}
	s.postToTakers(r, saved, "New "+kind+": "+saved.Title+" — due "+when(r, saved.DueAt))
	s.writeTutorView(w, r, saved, http.StatusOK)
}

// handleDuplicate copies an assessment as a new draft, so last year's Chapter 4
// test is a starting point rather than retyping.
func (s *Server) handleDuplicate(w http.ResponseWriter, r *http.Request) {
	a, ok := s.ownAssessment(w, r)
	if !ok {
		return
	}

	qs, err := s.classwork.Questions(r.Context(), a.ID)
	if err != nil {
		s.log.Error("reading questions", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not copy it")
		return
	}
	for i := range qs {
		qs[i].ID = newID()
	}

	a.ID, a.Title = newID(), "Copy of "+a.Title
	if len([]rune(a.Title)) > 120 {
		a.Title = string([]rune(a.Title)[:120])
	}
	a.OpensAt, a.DueAt, a.LateUntil = nil, nil, nil

	saved, err := s.classwork.CreateAssessment(r.Context(), a, qs)
	if err != nil {
		s.log.Error("copying an assessment", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not copy it")
		return
	}
	s.writeTutorView(w, r, saved, http.StatusCreated)
}

func (s *Server) handleArchiveAssessment(w http.ResponseWriter, r *http.Request) {
	a, ok := s.ownAssessment(w, r)
	if !ok {
		return
	}
	if err := s.classwork.ArchiveAssessment(r.Context(), a.ID); err != nil {
		s.log.Error("archiving", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not remove it")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAssessment(w http.ResponseWriter, r *http.Request) {
	if userOf(r).Role == store.RoleTutor {
		a, ok := s.ownAssessment(w, r)
		if ok {
			s.writeTutorView(w, r, a, http.StatusOK)
		}
		return
	}

	a, ok := s.assessmentForMe(w, r)
	if !ok {
		return
	}
	me := userOf(r)

	t, err := s.classwork.AttemptFor(r.Context(), a.ID, me.ID)
	var attempt *store.Attempt
	if err == nil {
		attempt = &t
	} else if !errors.Is(err, store.ErrNotFound) {
		s.log.Error("reading an attempt", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not open it")
		return
	}
	attempt = s.closeIfOverdue(r, a, attempt)

	qs, err := s.classwork.Questions(r.Context(), a.ID)
	if err != nil {
		s.log.Error("reading questions", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not open it")
		return
	}

	show := s.showMark(a, attempt)
	now := s.now()
	out := dressAssessment(a, totalPoints(qs))
	out.Students = nil
	out.Status = status(a, attempt, now, show)

	// A test's questions stay hidden until the student starts the clock. The
	// answers come back only once marks are out and nobody can still hand in.
	if a.Kind == store.KindAssignment || attempt != nil {
		keys := show && !now.Before(a.Window().Closes())
		if a.Shuffle && attempt != nil {
			qs = shuffled(qs, attempt.ID)
		}
		out.Questions = dressQuestions(qs, keys)
	} else {
		out.Paper = nil
	}

	if attempt != nil {
		answers, err := s.classwork.Answers(r.Context(), attempt.ID)
		if err != nil {
			s.log.Error("reading answers", "error", err)
			s.writeError(w, http.StatusInternalServerError, "could not open it")
			return
		}
		t := s.dressAttempt(*attempt, answers, show)
		out.Attempt = &t
	}

	s.writeJSON(w, http.StatusOK, out)
}

func shuffled(qs []store.Question, seed string) []store.Question {
	ids := make([]string, len(qs))
	byID := map[string]store.Question{}
	for i, q := range qs {
		ids[i] = q.ID
		byID[q.ID] = q
	}
	out := make([]store.Question, 0, len(qs))
	for _, id := range marking.Order(ids, seed) {
		out = append(out, byID[id])
	}
	return out
}

func totalPoints(qs []store.Question) int {
	n := 0
	for _, q := range qs {
		n += q.Points
	}
	return n
}

func (s *Server) writeTutorView(w http.ResponseWriter, r *http.Request, a store.Assessment, code int) {
	qs, err := s.classwork.Questions(r.Context(), a.ID)
	if err != nil {
		s.log.Error("reading questions", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not read it back")
		return
	}
	out := dressAssessment(a, totalPoints(qs))
	out.Questions = dressQuestions(qs, true)
	s.writeJSON(w, code, out)
}

// handleStart begins an attempt. For a test this starts the student's own clock,
// worked out on the server so a wrong laptop clock changes nothing.
func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	a, ok := s.assessmentForMe(w, r)
	if !ok {
		return
	}

	now := s.now()
	win := a.Window()

	// An existing attempt is handed back whether or not the window is still open,
	// so a student who refreshes mid-test lands back in it.
	if t, err := s.classwork.AttemptFor(r.Context(), a.ID, userOf(r).ID); err == nil {
		s.writeJSON(w, http.StatusOK, s.dressAttempt(t, nil, false))
		return
	}

	if err := win.CanStart(now); err != nil {
		s.writeError(w, http.StatusConflict, err.Error())
		return
	}

	deadline := win.Deadline(now)
	t, err := s.classwork.StartAttempt(r.Context(), store.Attempt{
		ID: newID(), AssessmentID: a.ID, StudentID: userOf(r).ID, StartedAt: now, DeadlineAt: &deadline,
	})
	if err != nil {
		s.log.Error("starting an attempt", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not start")
		return
	}

	s.writeJSON(w, http.StatusCreated, s.dressAttempt(t, nil, false))
}

type answerIn struct {
	Picked []int   `json:"picked"`
	Text   *string `json:"text"`
}

func (s *Server) handleAnswer(w http.ResponseWriter, r *http.Request) {
	t, a, ok := s.myOpenAttempt(w, r)
	if !ok {
		return
	}

	q, ok := s.questionOf(w, r, a.ID)
	if !ok {
		return
	}

	var in answerIn
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := fits(q, in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	err := s.classwork.SaveAnswer(r.Context(), store.Answer{AttemptID: t.ID, QuestionID: q.ID, Picked: in.Picked, Text: in.Text})
	if errors.Is(err, store.ErrHandedIn) {
		s.writeError(w, http.StatusConflict, "this has already been handed in")
		return
	}
	if err != nil {
		s.log.Error("saving an answer", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not save that answer")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func fits(q store.Question, in answerIn) error {
	switch q.Kind {
	case marking.Choice, marking.Multi:
		if q.Kind == marking.Choice && len(in.Picked) > 1 {
			return errors.New("pick one")
		}
		for _, p := range in.Picked {
			if p < 0 || p >= len(q.Choices) {
				return errors.New("that choice isn't there")
			}
		}
		if in.Text != nil {
			return errors.New("this question takes a choice, not text")
		}
	case marking.File:
		return errors.New("upload a file for this question")
	default:
		if in.Picked != nil {
			return errors.New("this question takes text")
		}
		if in.Text != nil && len(*in.Text) > maxAnswerText {
			return errors.New("that answer is too long")
		}
	}
	return nil
}

type eventIn struct {
	Kind string `json:"kind"`
}

// handleEvent counts tab switches. A browser can't block them, so the server
// records each one and hands the test in once the tutor's limit is passed.
func (s *Server) handleEvent(w http.ResponseWriter, r *http.Request) {
	t, a, ok := s.myOpenAttempt(w, r)
	if !ok {
		return
	}

	var in eventIn
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !slices.Contains([]string{"left", "back", "fullscreen_off", "paste"}, in.Kind) {
		s.writeError(w, http.StatusBadRequest, "unknown event")
		return
	}

	leaves, err := s.classwork.LogEvent(r.Context(), t.ID, in.Kind)
	if errors.Is(err, store.ErrHandedIn) {
		s.writeJSON(w, http.StatusOK, map[string]any{"leaves": t.Leaves, "submitted": true})
		return
	}
	if err != nil {
		s.log.Error("logging an event", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not log that")
		return
	}

	submitted := false
	if a.Kind == store.KindTest && a.MaxLeaves > 0 && leaves > a.MaxLeaves {
		s.classwork.LogEvent(r.Context(), t.ID, "auto_submit")
		if _, err := s.handIn(r, a, t, true); err == nil {
			submitted = true
		}
	}

	s.writeJSON(w, http.StatusOK, map[string]any{"leaves": leaves, "submitted": submitted})
}

func (s *Server) handleSubmit(w http.ResponseWriter, r *http.Request) {
	t, a, ok := s.myAttempt(w, r)
	if !ok {
		return
	}
	if t.SubmittedAt != nil {
		s.writeError(w, http.StatusConflict, "already handed in")
		return
	}

	done, err := s.handIn(r, a, t, false)
	if errors.Is(err, store.ErrHandedIn) {
		s.writeError(w, http.StatusConflict, "already handed in")
		return
	}
	if err != nil {
		s.log.Error("handing in", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not hand it in")
		return
	}

	s.writeJSON(w, http.StatusOK, s.dressAttempt(done, nil, s.showMark(a, &done)))
}

// handIn marks what can be marked and submits. A test handed in after its clock
// (the worker, or a page that was asleep) counts as automatic, not late.
func (s *Server) handIn(r *http.Request, a store.Assessment, t store.Attempt, auto bool) (store.Attempt, error) {
	return s.handInFor(r.Context(), userOf(r).ID, a, t, auto)
}

func (s *Server) handInFor(ctx context.Context, actor string, a store.Assessment, t store.Attempt, auto bool) (store.Attempt, error) {
	qs, err := s.classwork.Questions(ctx, a.ID)
	if err != nil {
		return store.Attempt{}, err
	}
	answers, err := s.classwork.Answers(ctx, t.ID)
	if err != nil {
		return store.Attempt{}, err
	}

	now := s.now()
	if t.DeadlineAt != nil && now.After(t.DeadlineAt.Add(marking.Grace)) {
		auto = true
	}
	late := a.Kind == store.KindAssignment && a.Window().Late(now)

	done, err := s.classwork.Submit(ctx, t.ID, late, auto, autoMarks(qs, answers))
	if err != nil {
		return store.Attempt{}, err
	}
	how := "student"
	if auto {
		how = "automatic"
	}
	s.watch.handIns.Add(1, "how", how)

	s.Broadcast(ctx, actor, []string{a.TutorID}, live.HandedIn, map[string]any{"assessment_id": a.ID, "name": a.Title, "student": t.StudentName})
	return done, nil
}

// SweepClasswork is the worker's turn: hand in tests whose clock ran out, and
// remind whoever hasn't handed in a day and an hour before the due time.
func (s *Server) SweepClasswork(ctx context.Context, now time.Time) {
	overdue, err := s.classwork.OverdueTests(ctx, now)
	if err != nil {
		s.log.Error("finding overdue tests", "error", err)
	}
	for _, t := range overdue {
		a, err := s.classwork.Assessment(ctx, t.AssessmentID)
		if err != nil {
			continue
		}
		if _, err := s.handInFor(ctx, "", a, t, true); err != nil && !errors.Is(err, store.ErrHandedIn) {
			s.log.Error("handing in an overdue test", "attempt_id", t.ID, "error", err)
		}
	}

	for _, r := range []struct {
		name   string
		within time.Duration
		words  string
	}{{"day", 24 * time.Hour, "tomorrow"}, {"hour", time.Hour, "within the hour"}} {
		due, err := s.classwork.DueWithin(ctx, now, r.within, r.name)
		if err != nil {
			s.log.Error("finding work due soon", "error", err)
			continue
		}
		for _, a := range due {
			if mine, err := s.classwork.ClaimReminder(ctx, a.ID, r.name); err != nil || !mine {
				continue
			}
			left, err := s.classwork.StillToHandIn(ctx, a.ID)
			if err != nil || len(left) == 0 {
				continue
			}
			s.Broadcast(ctx, "", left, live.ClassworkDue, map[string]any{"assessment_id": a.ID, "name": a.Title, "when": r.words})
		}
	}
}

func autoMarks(qs []store.Question, answers []store.Answer) map[string]*int {
	given := map[string]store.Answer{}
	for _, a := range answers {
		given[a.QuestionID] = a
	}

	marks := map[string]*int{}
	for _, q := range qs {
		a := given[q.ID]
		text := ""
		if a.Text != nil {
			text = *a.Text
		}
		points, done := marking.Mark(q.Rule(), marking.Answer{Picked: a.Picked, Text: text, HasFile: a.FilePath != nil})
		if done {
			p := points
			marks[q.ID] = &p
		} else {
			marks[q.ID] = nil
		}
	}
	return marks
}

func (s *Server) handleUnsubmit(w http.ResponseWriter, r *http.Request) {
	t, a, ok := s.myAttempt(w, r)
	if !ok {
		return
	}
	if a.Kind != store.KindAssignment || !s.now().Before(a.Window().Closes()) {
		s.writeError(w, http.StatusConflict, "this can no longer be changed")
		return
	}

	err := s.classwork.Unsubmit(r.Context(), t.ID)
	if errors.Is(err, store.ErrHandedIn) {
		s.writeError(w, http.StatusConflict, "it has been marked already")
		return
	}
	if err != nil {
		s.log.Error("unsubmitting", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not unsubmit")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// closeIfOverdue hands in a test whose clock ran out. The worker does it too; doing
// it on read means nobody ever sees "in progress" on a test that is over.
func (s *Server) closeIfOverdue(r *http.Request, a store.Assessment, t *store.Attempt) *store.Attempt {
	if t == nil || t.SubmittedAt != nil || a.Kind != store.KindTest || t.DeadlineAt == nil {
		return t
	}
	if !s.now().After(t.DeadlineAt.Add(marking.Grace)) {
		return t
	}

	done, err := s.handIn(r, a, *t, true)
	if err != nil {
		if fresh, err := s.classwork.AttemptByID(r.Context(), t.ID); err == nil {
			return &fresh
		}
		return t
	}
	return &done
}

func (s *Server) ownAssessment(w http.ResponseWriter, r *http.Request) (store.Assessment, bool) {
	a, err := s.classwork.Assessment(r.Context(), r.PathValue("id"))
	if err == nil && (a.TutorID != userOf(r).ID || a.ArchivedAt != nil) {
		err = store.ErrNotFound
	}
	return a, s.answerLookup(w, err)
}

// assessmentForMe is a published assessment set for the signed-in student that has
// opened. Anything else is a 404, so ids can't be used to peek at drafts.
func (s *Server) assessmentForMe(w http.ResponseWriter, r *http.Request) (store.Assessment, bool) {
	id := r.PathValue("id")
	a, err := s.classwork.Assessment(r.Context(), id)
	if err == nil {
		set, serr := s.classwork.SetFor(r.Context(), id, userOf(r).ID)
		switch {
		case serr != nil:
			err = serr
		case !set || a.State != store.Published || a.ArchivedAt != nil || (a.OpensAt != nil && s.now().Before(*a.OpensAt)):
			err = store.ErrNotFound
		}
	}
	return a, s.answerLookup(w, err)
}

func (s *Server) answerLookup(w http.ResponseWriter, err error) bool {
	if errors.Is(err, store.ErrNotFound) {
		s.writeError(w, http.StatusNotFound, "no such classwork")
		return false
	}
	if err != nil {
		s.log.Error("finding classwork", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not find that")
		return false
	}
	return true
}

func (s *Server) myAttempt(w http.ResponseWriter, r *http.Request) (store.Attempt, store.Assessment, bool) {
	t, err := s.classwork.AttemptByID(r.Context(), r.PathValue("id"))
	if err == nil && t.StudentID != userOf(r).ID {
		err = store.ErrNotFound
	}
	if !s.answerLookup(w, err) {
		return store.Attempt{}, store.Assessment{}, false
	}
	a, err := s.classwork.Assessment(r.Context(), t.AssessmentID)
	if !s.answerLookup(w, err) {
		return store.Attempt{}, store.Assessment{}, false
	}
	return t, a, true
}

// myOpenAttempt is an attempt that still takes answers: not handed in, and inside
// its deadline plus the network grace.
func (s *Server) myOpenAttempt(w http.ResponseWriter, r *http.Request) (store.Attempt, store.Assessment, bool) {
	t, a, ok := s.myAttempt(w, r)
	if !ok {
		return t, a, false
	}
	if t.SubmittedAt != nil {
		s.writeError(w, http.StatusConflict, "this has already been handed in")
		return t, a, false
	}
	if t.DeadlineAt != nil && s.now().After(t.DeadlineAt.Add(marking.Grace)) {
		s.closeIfOverdue(r, a, &t)
		s.writeError(w, http.StatusConflict, "time is up")
		return t, a, false
	}
	return t, a, true
}

func (s *Server) questionOf(w http.ResponseWriter, r *http.Request, assessmentID string) (store.Question, bool) {
	qs, err := s.classwork.Questions(r.Context(), assessmentID)
	if err != nil {
		s.log.Error("reading questions", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not read the question")
		return store.Question{}, false
	}
	i := slices.IndexFunc(qs, func(q store.Question) bool { return q.ID == r.PathValue("question") })
	if i < 0 {
		s.writeError(w, http.StatusNotFound, "no such question")
		return store.Question{}, false
	}
	return qs[i], true
}

// postToTakers drops a line into each student's thread and rings them, the same
// way a timetable change does.
func (s *Server) postToTakers(r *http.Request, a store.Assessment, line string) {
	takers, err := s.classwork.Takers(r.Context(), a.ID)
	if err != nil {
		s.log.Error("listing takers", "error", err)
		return
	}
	if len(takers) == 0 {
		return
	}

	me := userOf(r)
	batch := make([]store.Message, 0, len(takers))
	to := make([]string, 0, len(takers)+1)
	for _, u := range takers {
		batch = append(batch, store.Message{ID: newID(), StudentID: u.ID, SenderID: me.ID, Body: line})
		to = append(to, u.ID)
	}
	if err := s.messages.Announce(r.Context(), batch); err != nil {
		s.log.Error("posting classwork", "error", err)
	}
	s.tell(r, live.ClassworkSet, map[string]any{"assessment_id": a.ID, "name": a.Title, "body": line}, append(to, me.ID))
}

// when writes a due time in the tutor's own zone, which the page sends along,
// because the line is stored as text and read later by everyone.
func when(r *http.Request, t *time.Time) string {
	if t == nil {
		return "soon"
	}
	if zone, err := time.LoadLocation(r.URL.Query().Get("zone")); err == nil && r.URL.Query().Get("zone") != "" {
		return t.In(zone).Format("Mon 2 Jan, 15:04")
	}
	return t.UTC().Format("Mon 2 Jan, 15:04 UTC")
}
