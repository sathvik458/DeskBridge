package httpapi

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/sathvik458/deskbridge/backend/internal/live"
	"github.com/sathvik458/deskbridge/backend/internal/pass"
	"github.com/sathvik458/deskbridge/backend/internal/store"
)

// A code lasts a week: long enough to reach a family over WhatsApp, short enough that
// one lying in an old chat is no use to anyone.
const codeLife = 7 * 24 * time.Hour

var (
	currencyShape = regexp.MustCompile(`^[A-Z]{3}$`)
	dayShape      = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	usernameShape = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,29}$`)
)

type studentOut struct {
	ID       string  `json:"id"`
	Username string  `json:"username"`
	Name     string  `json:"name"`
	Phone    *string `json:"phone"`
	FeeMinor int64   `json:"fee_minor"`
	Currency string  `json:"currency"`
	JoinedOn string  `json:"joined_on"`
	Note     *string `json:"note"`
	Claimed  bool    `json:"claimed"`
	CodeLive bool    `json:"code_live"`
	Archived bool    `json:"archived"`
}

func dressStudent(e store.Enrolment) studentOut {
	return studentOut{
		ID: e.Student.ID, Username: e.Student.Username, Name: e.Student.DisplayName,
		Phone: e.Phone, FeeMinor: e.FeeMinor, Currency: e.Currency, JoinedOn: e.JoinedOn,
		Note: e.Note, Claimed: e.Claimed, CodeLive: e.CodeLive, Archived: e.Archived(),
	}
}

type newStudentIn struct {
	Name     string  `json:"name"`
	Username string  `json:"username"`
	Phone    *string `json:"phone"`
	FeeMinor int64   `json:"fee_minor"`
	Currency string  `json:"currency"`
	JoinedOn string  `json:"joined_on"`
	Note     *string `json:"note"`
}

type studentEdit struct {
	Name     *string `json:"name"`
	Phone    *string `json:"phone"`
	FeeMinor *int64  `json:"fee_minor"`
	Currency *string `json:"currency"`
	Note     *string `json:"note"`
	Archived *bool   `json:"archived"`
}

type codeOut struct {
	Student studentOut `json:"student"`
	Code    string     `json:"setup_code"`
	Expires string     `json:"expires_at"`
}

// studentsOnly is for the few things only a student does, like sitting a test.
func (s *Server) studentsOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if userOf(r).Role != store.RoleStudent {
			s.writeError(w, http.StatusForbidden, "only students do that")
			return
		}
		next(w, r)
	}
}

// tutorsOnly guards everything about the practice itself: the roster, the money,
// the timetable. A student can see their own side of those, never the whole.
func (s *Server) tutorsOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if userOf(r).Role != store.RoleTutor {
			s.writeError(w, http.StatusForbidden, "only the tutor can do that")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleRoster(w http.ResponseWriter, r *http.Request) {
	everyone := r.URL.Query().Get("archived") == "1"

	list, err := s.roster.Roster(r.Context(), userOf(r).ID, everyone)
	if err != nil {
		s.log.Error("reading the roster", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not read your students")
		return
	}

	out := make([]studentOut, 0, len(list))
	for _, e := range list {
		out = append(out, dressStudent(e))
	}

	s.writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAddStudent(w http.ResponseWriter, r *http.Request) {
	var in newStudentIn
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 60 {
		s.writeError(w, http.StatusBadRequest, "a name of up to 60 characters is needed")
		return
	}
	if in.FeeMinor < 0 {
		s.writeError(w, http.StatusBadRequest, "the fee cannot be negative")
		return
	}

	currency, err := cleanCurrency(in.Currency)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	joined := strings.TrimSpace(in.JoinedOn)
	if joined == "" {
		joined = s.now().Format(time.DateOnly)
	}
	if !dayShape.MatchString(joined) {
		s.writeError(w, http.StatusBadRequest, "joined_on must look like 2026-12-01")
		return
	}

	username, err := s.pickUsername(r, in.Username, name)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	code := pass.NewCode()
	expires := s.now().Add(codeLife)

	added, err := s.roster.AddStudent(r.Context(), store.Enrolment{
		Student:  store.User{ID: newID(), Username: username, DisplayName: name},
		TutorID:  userOf(r).ID,
		Phone:    trimmedOrNil(in.Phone),
		FeeMinor: in.FeeMinor,
		Currency: currency,
		JoinedOn: joined,
		Note:     trimmedOrNil(in.Note),
	}, pass.CodeHash(code), expires)
	if errors.Is(err, store.ErrUsernameTaken) {
		s.writeError(w, http.StatusConflict, "that username is taken")
		return
	}
	if err != nil {
		s.log.Error("adding a student", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not add the student")
		return
	}

	s.tell(r, live.RosterChanged, map[string]any{"student_id": added.Student.ID}, s.tutorOnlyAudience(r))

	s.writeJSON(w, http.StatusCreated, codeOut{
		Student: dressStudent(added), Code: code, Expires: expires.Format(time.RFC3339),
	})
}

func (s *Server) handleEditStudent(w http.ResponseWriter, r *http.Request) {
	var in studentEdit
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	e, ok := s.ownStudent(w, r, r.PathValue("id"))
	if !ok {
		return
	}

	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || len([]rune(name)) > 60 {
			s.writeError(w, http.StatusBadRequest, "a name of up to 60 characters is needed")
			return
		}
		e.Student.DisplayName = name
	}
	if in.Phone != nil {
		e.Phone = trimmedOrNil(in.Phone)
	}
	if in.Note != nil {
		e.Note = trimmedOrNil(in.Note)
	}
	if in.FeeMinor != nil {
		if *in.FeeMinor < 0 {
			s.writeError(w, http.StatusBadRequest, "the fee cannot be negative")
			return
		}
		e.FeeMinor = *in.FeeMinor
	}
	if in.Currency != nil {
		c, err := cleanCurrency(*in.Currency)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		e.Currency = c
	}

	saved, err := s.roster.UpdateEnrolment(r.Context(), e)
	if err == nil && in.Archived != nil && *in.Archived != saved.Archived() {
		saved, err = s.roster.SetArchived(r.Context(), e.Student.ID, *in.Archived)
	}
	if err != nil {
		s.log.Error("updating a student", "student_id", e.Student.ID, "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not save that")
		return
	}

	s.tell(r, live.RosterChanged, map[string]any{"student_id": saved.Student.ID}, s.tutorOnlyAudience(r))

	s.writeJSON(w, http.StatusOK, dressStudent(saved))
}

// handleNewCode is how a tutor helps a student who has forgotten their password, or
// whose first code ran out before they used it.
func (s *Server) handleNewCode(w http.ResponseWriter, r *http.Request) {
	e, ok := s.ownStudent(w, r, r.PathValue("id"))
	if !ok {
		return
	}

	code := pass.NewCode()
	expires := s.now().Add(codeLife)

	if err := s.roster.SetSetupCode(r.Context(), e.Student.ID, pass.CodeHash(code), expires); err != nil {
		s.log.Error("setting a setup code", "student_id", e.Student.ID, "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not make a new code")
		return
	}

	fresh, err := s.roster.Enrolment(r.Context(), e.Student.ID)
	if err != nil {
		s.log.Error("reading a student back", "student_id", e.Student.ID, "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not make a new code")
		return
	}

	s.writeJSON(w, http.StatusOK, codeOut{
		Student: dressStudent(fresh), Code: code, Expires: expires.Format(time.RFC3339),
	})
}

type joinIn struct {
	Username string `json:"username"`
	Code     string `json:"code"`
	Password string `json:"password"`
	Label    string `json:"label"`
}

// handleJoin swaps a setup code for the student's own password. A code is also how
// a lost password is replaced, so every other login is ended.
func (s *Server) handleJoin(w http.ResponseWriter, r *http.Request) {
	var in joinIn
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	creds, err := credentials{Username: in.Username, Password: in.Password, Label: in.Label}.clean()
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if !s.letThrough(w, r, creds.Username) {
		return
	}

	if err := pass.Check(creds.Password); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	hash, err := pass.Hash(creds.Password)
	if err != nil {
		s.log.Error("hashing a password", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not set that up")
		return
	}

	u, err := s.roster.UseSetupCode(r.Context(), creds.Username,
		func(stored string) bool { return pass.CodeMatches(stored, in.Code) }, hash)
	if errors.Is(err, store.ErrCodeRefused) {
		s.writeError(w, http.StatusUnauthorized, "that code is wrong or has run out; ask your tutor for a new one")
		return
	}
	if err != nil {
		s.log.Error("using a setup code", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not set that up")
		return
	}

	if _, err := s.logins.EndAllLogins(r.Context(), u.ID); err != nil {
		s.log.Error("ending old logins", "user_id", u.ID, "error", err)
	}

	s.byName.Forget(creds.Username)
	s.log.Info("student joined", "user_id", u.ID)

	s.begin(w, r, u, creds.Label)
}

// ownStudent loads a student and checks they are on the signed-in tutor's roster,
// so an id from someone else's practice is a plain 404.
func (s *Server) ownStudent(w http.ResponseWriter, r *http.Request, id string) (store.Enrolment, bool) {
	e, err := s.roster.Enrolment(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && e.TutorID != userOf(r).ID) {
		s.writeError(w, http.StatusNotFound, "no such student")
		return store.Enrolment{}, false
	}
	if err != nil {
		s.log.Error("looking up a student", "student_id", id, "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not find that student")
		return store.Enrolment{}, false
	}

	return e, true
}

// pickUsername takes the tutor's choice if there is one, otherwise makes one from the
// name, adding a number until it is free: "aarav", "aarav2", "aarav3".
func (s *Server) pickUsername(r *http.Request, asked, name string) (string, error) {
	asked = strings.ToLower(strings.TrimSpace(asked))
	if asked != "" {
		if !usernameShape.MatchString(asked) {
			return "", errors.New("a username is 3 to 30 letters, digits, dots, dashes or underscores")
		}
		return asked, nil
	}

	base := usernameFrom(name)

	for n := 1; n < 1000; n++ {
		try := base
		if n > 1 {
			try = base + strconv.Itoa(n)
		}

		taken, err := s.roster.UsernameTaken(r.Context(), try)
		if err != nil {
			return "", err
		}
		if !taken {
			return try, nil
		}
	}

	return "", errors.New("could not find a free username; pick one")
}

func usernameFrom(name string) string {
	b := strings.Builder{}
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case unicode.IsSpace(r) && b.Len() > 0:
			b.WriteRune('.')
		}
		if b.Len() >= 20 {
			break
		}
	}

	out := strings.Trim(b.String(), ".")
	for strings.Contains(out, "..") {
		out = strings.ReplaceAll(out, "..", ".")
	}
	// Names written only in another script leave nothing behind.
	if len(out) < 3 {
		out = "student" + out
	}

	return out
}

func cleanCurrency(raw string) (string, error) {
	c := strings.ToUpper(strings.TrimSpace(raw))
	if c == "" {
		return "INR", nil
	}
	if !currencyShape.MatchString(c) {
		return "", errors.New("currency is a three-letter code like INR, BHD or USD")
	}
	return c, nil
}
