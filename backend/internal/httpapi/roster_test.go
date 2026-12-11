package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/pass"
	"github.com/sathvik458/deskbridge/backend/internal/store"
)

// The fake starts with the default student already enrolled under the default tutor,
// which is the shape every other test in this package assumes.
type fakeRosterStore struct {
	mu     sync.Mutex
	rows   map[string]store.Enrolment
	codes  map[string]string
	hashes map[string]string
	err    error
}

func newFakeRosterStore() *fakeRosterStore {
	return &fakeRosterStore{
		rows: map[string]store.Enrolment{
			studentID: {
				Student:  store.User{ID: studentID, Username: "student", DisplayName: "Student", Role: store.RoleStudent},
				TutorID:  helperID,
				FeeMinor: 300000,
				Currency: "INR",
				JoinedOn: "2026-06-01",
				Claimed:  true,
			},
		},
		codes:  map[string]string{},
		hashes: map[string]string{},
	}
}

func (f *fakeRosterStore) AddStudent(_ context.Context, e store.Enrolment, codeHash string, _ time.Time) (store.Enrolment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.err != nil {
		return store.Enrolment{}, f.err
	}
	for _, row := range f.rows {
		if row.Student.Username == e.Student.Username {
			return store.Enrolment{}, store.ErrUsernameTaken
		}
	}

	e.CodeLive = true
	e.Student.Role = store.RoleStudent
	f.rows[e.Student.ID] = e
	f.codes[e.Student.ID] = codeHash
	return e, nil
}

func (f *fakeRosterStore) Enrolment(_ context.Context, id string) (store.Enrolment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.err != nil {
		return store.Enrolment{}, f.err
	}
	e, ok := f.rows[id]
	if !ok {
		return store.Enrolment{}, store.ErrNotFound
	}
	return e, nil
}

func (f *fakeRosterStore) Roster(_ context.Context, tutorID string, withArchived bool) ([]store.Enrolment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.err != nil {
		return nil, f.err
	}
	out := []store.Enrolment{}
	for _, e := range f.rows {
		if e.TutorID == tutorID && (withArchived || !e.Archived()) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *fakeRosterStore) UpdateEnrolment(_ context.Context, e store.Enrolment) (store.Enrolment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.rows[e.Student.ID] = e
	return e, f.err
}

func (f *fakeRosterStore) SetArchived(_ context.Context, id string, archived bool) (store.Enrolment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	e := f.rows[id]
	e.ArchivedAt = nil
	if archived {
		at := fixedNow
		e.ArchivedAt = &at
	}
	f.rows[id] = e
	return e, f.err
}

func (f *fakeRosterStore) SetSetupCode(_ context.Context, id, codeHash string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	e := f.rows[id]
	e.CodeLive = true
	f.rows[id] = e
	f.codes[id] = codeHash
	return f.err
}

func (f *fakeRosterStore) UseSetupCode(_ context.Context, username string, matches func(string) bool, passHash string) (store.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	for id, e := range f.rows {
		if e.Student.Username != username {
			continue
		}
		code := f.codes[id]
		if code == "" || !matches(code) {
			break
		}
		delete(f.codes, id)
		f.hashes[id] = passHash
		e.Claimed, e.CodeLive = true, false
		f.rows[id] = e
		return e.Student, nil
	}

	return store.User{}, store.ErrCodeRefused
}

func (f *fakeRosterStore) UsernameTaken(_ context.Context, username string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	for _, e := range f.rows {
		if e.Student.Username == username {
			return true, nil
		}
	}
	return username == "tutor", nil
}

func asTutor(method, path, body string) *http.Request {
	r := signedInAs(httptest.NewRequest(method, path, strings.NewReader(body)), helperToken)
	r.Header.Set("Content-Type", "application/json")
	return r
}

func asStudent(method, path, body string) *http.Request {
	r := signedIn(httptest.NewRequest(method, path, strings.NewReader(body)))
	r.Header.Set("Content-Type", "application/json")
	return r
}

func readJSON[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()

	var v T
	if err := json.NewDecoder(rec.Body).Decode(&v); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body, err)
	}
	return v
}

func TestTheRosterIsTheTutorsAlone(t *testing.T) {
	s := newTestServer(t, time.Now())

	if rec := fire(t, s, asStudent(http.MethodGet, "/api/students", "")); rec.Code != http.StatusForbidden {
		t.Errorf("student status = %d, want 403", rec.Code)
	}

	rec := fire(t, s, asTutor(http.MethodGet, "/api/students", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("tutor status = %d, body %s", rec.Code, rec.Body)
	}
	if got := readJSON[[]studentOut](t, rec); len(got) != 1 || got[0].ID != studentID {
		t.Errorf("roster = %+v, want the one enrolled student", got)
	}
}

func TestAddingAStudentHandsBackACodeThatWorksOnce(t *testing.T) {
	s := newTestServer(t, time.Now())

	rec := fire(t, s, asTutor(http.MethodPost, "/api/students", `{"name":"Aarav Rao","fee_minor":250000}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}

	added := readJSON[codeOut](t, rec)
	if added.Student.Username != "aarav.rao" && added.Student.Username != "aarav" {
		t.Errorf("username = %q, want one made from the name", added.Student.Username)
	}
	if added.Student.Currency != "INR" || added.Code == "" {
		t.Errorf("added = %+v, want INR by default and a code", added)
	}

	join := `{"username":"` + added.Student.Username + `","code":"` + strings.ToLower(added.Code) + `","password":"a long enough password"}`

	first := fire(t, s, guarded(httptest.NewRequest(http.MethodPost, "/api/auth/join", strings.NewReader(join))))
	if first.Code != http.StatusOK && first.Code != http.StatusCreated {
		t.Fatalf("join status = %d, body %s", first.Code, first.Body)
	}

	again := fire(t, s, guarded(httptest.NewRequest(http.MethodPost, "/api/auth/join", strings.NewReader(join))))
	if again.Code != http.StatusUnauthorized {
		t.Errorf("second join status = %d, want 401", again.Code)
	}
}

func TestAddStudentRefusesBadInput(t *testing.T) {
	for name, body := range map[string]string{
		"no name":      `{"fee_minor":100}`,
		"negative fee": `{"name":"Mira","fee_minor":-5}`,
		"odd currency": `{"name":"Mira","currency":"rupees"}`,
		"bad username": `{"name":"Mira","username":"x"}`,
	} {
		t.Run(name, func(t *testing.T) {
			s := newTestServer(t, time.Now())
			if rec := fire(t, s, asTutor(http.MethodPost, "/api/students", body)); rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400. body %s", rec.Code, rec.Body)
			}
		})
	}
}

func TestATakenUsernameIsAConflict(t *testing.T) {
	s := newTestServer(t, time.Now())

	rec := fire(t, s, asTutor(http.MethodPost, "/api/students", `{"name":"Someone","username":"student"}`))
	if rec.Code != http.StatusConflict {
		t.Errorf("status = %d, want 409. body %s", rec.Code, rec.Body)
	}
}

func TestEditingAStudentKeepsWhatWasNotSent(t *testing.T) {
	s := newTestServer(t, time.Now())

	rec := fire(t, s, asTutor(http.MethodPatch, "/api/students/"+studentID, `{"fee_minor":350000,"archived":true}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}

	got := readJSON[studentOut](t, rec)
	if got.FeeMinor != 350000 || !got.Archived || got.Name != "Student" || got.Currency != "INR" {
		t.Errorf("after edit = %+v", got)
	}
}

func TestAnotherTutorsStudentIsNotFound(t *testing.T) {
	s := newTestServer(t, time.Now())

	if rec := fire(t, s, asTutor(http.MethodPost, "/api/students/someone-else/code", "")); rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestANewCodeReplacesTheOldOne(t *testing.T) {
	roster := newFakeRosterStore()
	roster.codes[studentID] = pass.CodeHash("AAAA-BBBB")

	s := newTestServer(t, time.Now())
	s.roster = roster

	rec := fire(t, s, asTutor(http.MethodPost, "/api/students/"+studentID+"/code", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}

	fresh := readJSON[codeOut](t, rec)
	if pass.CodeMatches(roster.codes[studentID], "AAAA-BBBB") {
		t.Error("the old code still works")
	}
	if !pass.CodeMatches(roster.codes[studentID], fresh.Code) {
		t.Error("the new code does not match what is stored")
	}
}
