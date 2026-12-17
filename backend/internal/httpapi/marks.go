package httpapi

import (
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/live"
	"github.com/sathvik458/deskbridge/backend/internal/store"
	"github.com/sathvik458/deskbridge/backend/internal/vault"
)

const maxHandIn = 25 << 20

type rosterRow struct {
	StudentID string      `json:"student_id"`
	Name      string      `json:"name"`
	Status    string      `json:"status"`
	Attempt   *attemptOut `json:"attempt"`
}

// handleResults is the marking table: every student it was set for, whether
// they started, and where their attempt stands.
func (s *Server) handleResults(w http.ResponseWriter, r *http.Request) {
	a, ok := s.ownAssessment(w, r)
	if !ok {
		return
	}

	takers, err := s.classwork.Takers(r.Context(), a.ID)
	if err != nil {
		s.log.Error("listing takers", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not read the results")
		return
	}
	attempts, err := s.classwork.Attempts(r.Context(), a.ID)
	if err != nil {
		s.log.Error("listing attempts", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not read the results")
		return
	}

	byStudent := map[string]store.Attempt{}
	for _, t := range attempts {
		byStudent[t.StudentID] = t
	}

	now := s.now()
	out := []rosterRow{}
	seen := map[string]bool{}
	add := func(id, name string, t *store.Attempt) {
		row := rosterRow{StudentID: id, Name: name}
		if a.DueAt != nil {
			t = s.closeIfOverdue(r, a, t)
			row.Status = status(a, t, now, t != nil && t.GradedAt != nil)
		}
		if t != nil {
			d := s.dressAttempt(*t, nil, true)
			row.Attempt = &d
		}
		out = append(out, row)
		seen[id] = true
	}

	for _, u := range takers {
		if t, ok := byStudent[u.ID]; ok {
			add(u.ID, u.DisplayName, &t)
		} else {
			add(u.ID, u.DisplayName, nil)
		}
	}
	// Someone who left the roster after handing in still has work worth marking.
	for _, t := range attempts {
		if !seen[t.StudentID] {
			add(t.StudentID, t.StudentName, &t)
		}
	}

	s.writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAttempt(w http.ResponseWriter, r *http.Request) {
	t, a, ok := s.reachAttempt(w, r)
	if !ok {
		return
	}

	answers, err := s.classwork.Answers(r.Context(), t.ID)
	if err != nil {
		s.log.Error("reading answers", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not open it")
		return
	}

	tutor := userOf(r).Role == store.RoleTutor
	out := s.dressAttempt(t, answers, tutor || s.showMark(a, &t))

	if tutor {
		events, err := s.classwork.Events(r.Context(), t.ID)
		if err != nil {
			s.log.Error("reading events", "error", err)
		}
		for _, e := range events {
			out.Events = append(out.Events, eventOut{Kind: e.Kind, At: e.At.Format(time.RFC3339)})
		}
	}

	s.writeJSON(w, http.StatusOK, out)
}

type gradeLine struct {
	QuestionID string  `json:"question_id"`
	Points     int     `json:"points"`
	Note       *string `json:"note"`
}

type gradeIn struct {
	Marks    []gradeLine `json:"marks"`
	Feedback *string     `json:"feedback"`
	Finish   bool        `json:"finish"`
}

func (s *Server) handleGrade(w http.ResponseWriter, r *http.Request) {
	t, a, ok := s.reachAttempt(w, r)
	if !ok {
		return
	}
	if t.SubmittedAt == nil {
		s.writeError(w, http.StatusConflict, "this hasn't been handed in yet")
		return
	}

	var in gradeIn
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	qs, err := s.classwork.Questions(r.Context(), a.ID)
	if err != nil {
		s.log.Error("reading questions", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not save the marks")
		return
	}
	limit := map[string]int{}
	for _, q := range qs {
		limit[q.ID] = q.Points
	}

	marks := map[string]store.Given{}
	for _, m := range in.Marks {
		most, ok := limit[m.QuestionID]
		switch {
		case !ok:
			s.writeError(w, http.StatusBadRequest, "no such question")
			return
		case m.Points < 0 || m.Points > most:
			s.writeError(w, http.StatusBadRequest, fmt.Sprintf("marks for that question go from 0 to %d", most))
			return
		}
		marks[m.QuestionID] = store.Given{Points: m.Points, Note: trimmedOrNil(m.Note)}
	}

	done, err := s.classwork.Grade(r.Context(), t.ID, marks, trimmedOrNil(in.Feedback), in.Finish)
	if errors.Is(err, store.ErrUnmarked) {
		s.writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		s.log.Error("saving marks", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not save the marks")
		return
	}

	if in.Finish && s.showMark(a, &done) {
		s.tell(r, live.ClassworkMarked, map[string]any{"assessment_id": a.ID, "name": a.Title}, []string{t.StudentID})
	}
	s.writeJSON(w, http.StatusOK, s.dressAttempt(done, nil, true))
}

// handleRelease shows marks to students when the results policy is "manual",
// and tells everyone who has one.
func (s *Server) handleRelease(w http.ResponseWriter, r *http.Request) {
	a, ok := s.ownAssessment(w, r)
	if !ok {
		return
	}
	if err := s.classwork.ReleaseMarks(r.Context(), a.ID); err != nil {
		s.log.Error("releasing marks", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not release the marks")
		return
	}

	attempts, err := s.classwork.Attempts(r.Context(), a.ID)
	if err == nil {
		var to []string
		for _, t := range attempts {
			if t.GradedAt != nil {
				to = append(to, t.StudentID)
			}
		}
		if len(to) > 0 {
			s.tell(r, live.ClassworkMarked, map[string]any{"assessment_id": a.ID, "name": a.Title}, to)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRetake(w http.ResponseWriter, r *http.Request) {
	t, _, ok := s.reachAttempt(w, r)
	if !ok {
		return
	}
	if err := s.classwork.Retake(r.Context(), t.ID); err != nil {
		s.log.Error("allowing a retake", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not reset it")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// reachAttempt is an attempt the signed-in person may look at: their own, or any
// on the tutor's own assessments.
func (s *Server) reachAttempt(w http.ResponseWriter, r *http.Request) (store.Attempt, store.Assessment, bool) {
	t, err := s.classwork.AttemptByID(r.Context(), r.PathValue("id"))
	var a store.Assessment
	if err == nil {
		a, err = s.classwork.Assessment(r.Context(), t.AssessmentID)
	}
	if err == nil {
		me := userOf(r)
		if (me.Role == store.RoleTutor && a.TutorID != me.ID) || (me.Role != store.RoleTutor && t.StudentID != me.ID) {
			err = store.ErrNotFound
		}
	}
	return t, a, s.answerLookup(w, err)
}

// handlePaper takes the question paper, a PDF the students read beside the
// answer boxes.
func (s *Server) handlePaper(w http.ResponseWriter, r *http.Request) {
	a, ok := s.ownAssessment(w, r)
	if !ok {
		return
	}

	part, ok := s.onePart(w, r)
	if !ok {
		return
	}
	defer part.Close()

	name := tidyName(part.FileName())
	if !strings.EqualFold(guessType(name), "application/pdf") {
		s.writeError(w, http.StatusBadRequest, "the question paper has to be a PDF")
		return
	}

	receipt, status, err := s.keep(part)
	if err != nil {
		s.writeError(w, status, err.Error())
		return
	}

	old, err := s.classwork.SetPaper(r.Context(), a.ID, receipt.Path, name)
	if err != nil {
		s.vault.Discard(receipt.Path)
		s.log.Error("attaching a paper", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not attach it")
		return
	}
	if old != nil {
		s.vault.Discard(*old)
	}

	fresh, err := s.classwork.Assessment(r.Context(), a.ID)
	if err != nil {
		s.writeError(w, http.StatusInternalServerError, "could not read it back")
		return
	}
	s.writeTutorView(w, r, fresh, http.StatusOK)
}

// handleViewPaper shows the paper inline. A student sees a test's paper only once
// they have started, so nobody reads the questions before the clock runs.
func (s *Server) handleViewPaper(w http.ResponseWriter, r *http.Request) {
	var a store.Assessment
	if userOf(r).Role == store.RoleTutor {
		var ok bool
		if a, ok = s.ownAssessment(w, r); !ok {
			return
		}
	} else {
		var ok bool
		if a, ok = s.assessmentForMe(w, r); !ok {
			return
		}
		if a.Kind == store.KindTest {
			if _, err := s.classwork.AttemptFor(r.Context(), a.ID, userOf(r).ID); err != nil {
				s.writeError(w, http.StatusNotFound, "start the test to see the paper")
				return
			}
		}
	}

	if a.PaperPath == nil {
		s.writeError(w, http.StatusNotFound, "there is no question paper")
		return
	}
	s.serveStored(w, r, *a.PaperPath, *a.PaperName, "application/pdf", true)
}

// handleHandInFile is a student uploading their answer sheet for a file question.
func (s *Server) handleHandInFile(w http.ResponseWriter, r *http.Request) {
	t, a, ok := s.myOpenAttempt(w, r)
	if !ok {
		return
	}
	q, ok := s.questionOf(w, r, a.ID)
	if !ok {
		return
	}
	if q.Kind != "file" {
		s.writeError(w, http.StatusBadRequest, "this question doesn't take a file")
		return
	}

	part, ok := s.onePart(w, r)
	if !ok {
		return
	}
	defer part.Close()

	name := tidyName(part.FileName())
	if name == "" {
		s.writeError(w, http.StatusBadRequest, "the file needs a name")
		return
	}

	receipt, status, err := s.keep(part)
	if err != nil {
		s.writeError(w, status, err.Error())
		return
	}

	old, err := s.classwork.ReplaceFile(r.Context(), store.Answer{
		AttemptID: t.ID, QuestionID: q.ID, FilePath: &receipt.Path, FileName: &name, FileSize: receipt.Size,
	})
	if err != nil {
		s.vault.Discard(receipt.Path)
		if errors.Is(err, store.ErrHandedIn) {
			s.writeError(w, http.StatusConflict, "this has already been handed in")
			return
		}
		s.log.Error("saving a handed-in file", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not save the file")
		return
	}
	if old != nil && *old != receipt.Path {
		s.vault.Discard(*old)
	}

	s.writeJSON(w, http.StatusOK, answerOut{QuestionID: q.ID, File: &name, FileSize: receipt.Size})
}

func (s *Server) handleAnswerFile(w http.ResponseWriter, r *http.Request) {
	t, _, ok := s.reachAttempt(w, r)
	if !ok {
		return
	}

	answers, err := s.classwork.Answers(r.Context(), t.ID)
	if err != nil {
		s.log.Error("reading answers", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not open it")
		return
	}
	for _, a := range answers {
		if a.QuestionID == r.PathValue("question") && a.FilePath != nil {
			s.serveStored(w, r, *a.FilePath, *a.FileName, guessType(*a.FileName), false)
			return
		}
	}
	s.writeError(w, http.StatusNotFound, "no file was handed in for that question")
}

func (s *Server) onePart(w http.ResponseWriter, r *http.Request) (*multipart.Part, bool) {
	if err := s.stretch(w); err != nil {
		s.log.Error("extending the upload deadlines", "error", err)
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxHandIn+(1<<20))

	parts, err := r.MultipartReader()
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "expected a multipart/form-data body")
		return nil, false
	}
	for {
		part, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			s.writeError(w, http.StatusBadRequest, "no file part in the request")
			return nil, false
		}
		if err != nil {
			s.writeError(w, http.StatusBadRequest, "the upload body ended early")
			return nil, false
		}
		if part.FormName() == uploadField {
			return part, true
		}
		part.Close()
	}
}

func (s *Server) keep(part *multipart.Part) (vault.Receipt, int, error) {
	receipt, err := s.vault.Keep(newID(), part, maxHandIn)
	if errors.Is(err, vault.ErrTooBig) {
		return receipt, http.StatusRequestEntityTooLarge, errors.New("files must be under 25 MB")
	}
	if err != nil {
		s.log.Error("storing an upload", "error", err)
		return receipt, http.StatusInternalServerError, errors.New("could not store the file")
	}
	if receipt.Size == 0 {
		s.vault.Discard(receipt.Path)
		return receipt, http.StatusBadRequest, errors.New("the file is empty")
	}
	return receipt, 0, nil
}

// serveStored sends a vault file. Only a PDF or an image is shown in the page;
// everything else goes out as a download, for the same reason notes do.
func (s *Server) serveStored(w http.ResponseWriter, r *http.Request, path, name, contentType string, inline bool) {
	handle, err := s.vault.Read(path)
	if err != nil {
		s.log.Error("opening a stored file", "error", err)
		s.writeError(w, http.StatusInternalServerError, "the file is missing from disk")
		return
	}
	defer handle.Close()

	h := w.Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	base, _, _ := strings.Cut(contentType, ";")
	if inline || isInlineSafe(base) {
		h.Set("Content-Type", base)
		h.Set("Content-Disposition", inlineHeader(name))
	} else {
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Content-Disposition", attachmentHeader(name))
	}

	if err := s.stretch(w); err != nil {
		s.log.Error("extending the download deadlines", "error", err)
	}
	http.ServeContent(w, r, "", time.Time{}, handle)
}
