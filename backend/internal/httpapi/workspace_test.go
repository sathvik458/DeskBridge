package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"
)

type fakeWorkspaceStore struct {
	switches map[string]bool
	settings map[string]string
	reads    int
}

func newFakeWorkspaceStore() *fakeWorkspaceStore {
	return &fakeWorkspaceStore{switches: map[string]bool{}, settings: map[string]string{}}
}

func (f *fakeWorkspaceStore) ModuleSwitches(context.Context) (map[string]bool, error) {
	f.reads++
	out := map[string]bool{}
	for k, v := range f.switches {
		out[k] = v
	}
	return out, nil
}

func (f *fakeWorkspaceStore) SetModule(_ context.Context, key string, on bool) error {
	f.switches[key] = on
	return nil
}

func (f *fakeWorkspaceStore) Settings(context.Context) (map[string]string, error) {
	return f.settings, nil
}

func (f *fakeWorkspaceStore) SaveSettings(_ context.Context, values map[string]string) error {
	for k, v := range values {
		f.settings[k] = v
	}
	return nil
}

func TestASwitchedOffModuleDisappears(t *testing.T) {
	s := newTestServer(t, time.Now())

	if rec := fire(t, s, asTutor(http.MethodGet, "/api/payments", "")); rec.Code != http.StatusOK {
		t.Fatalf("fees on: %d", rec.Code)
	}

	if rec := fire(t, s, asTutor(http.MethodPut, "/api/workspace/modules/fees", `{"on":false}`)); rec.Code != http.StatusOK {
		t.Fatalf("switching off: %d %s", rec.Code, rec.Body)
	}
	if rec := fire(t, s, asTutor(http.MethodGet, "/api/payments", "")); rec.Code != http.StatusNotFound {
		t.Errorf("fees off: %d, want 404", rec.Code)
	}
	// Messages are core and stay.
	if rec := fire(t, s, asStudent(http.MethodGet, "/api/messages", "")); rec.Code != http.StatusOK {
		t.Errorf("messages with fees off: %d", rec.Code)
	}
}

func TestTurningOffClassesTakesTheLibraryWithIt(t *testing.T) {
	s := newTestServer(t, time.Now())
	fire(t, s, asTutor(http.MethodPut, "/api/workspace/modules/classes", `{"on":false}`))

	got := readJSON[workspaceOut](t, fire(t, s, asStudent(http.MethodGet, "/api/workspace", "")))
	for _, m := range got.Modules {
		if (m.Key == "classes" || m.Key == "library") && m.On {
			t.Errorf("%s is still on", m.Key)
		}
	}
}

func TestOnlyTheTutorRunsTheWorkspace(t *testing.T) {
	s := newTestServer(t, time.Now())

	if rec := fire(t, s, asStudent(http.MethodPut, "/api/workspace/modules/fees", `{"on":false}`)); rec.Code != http.StatusForbidden {
		t.Errorf("student switching: %d", rec.Code)
	}
	if rec := fire(t, s, asTutor(http.MethodPut, "/api/workspace/modules/payroll", `{"on":true}`)); rec.Code != http.StatusNotFound {
		t.Errorf("unknown module: %d", rec.Code)
	}
}

func TestAWorkspaceCanRenameItsPeople(t *testing.T) {
	s := newTestServer(t, time.Now())

	rec := fire(t, s, asTutor(http.MethodPut, "/api/workspace", `{"name":"Bright Minds","teacher":"Coach"}`))
	got := readJSON[workspaceOut](t, rec)
	if got.Words["name"] != "Bright Minds" || got.Words["teacher"] != "Coach" || got.Words["student"] != "Student" {
		t.Errorf("words = %v", got.Words)
	}
	if rec := fire(t, s, asTutor(http.MethodPut, "/api/workspace", `{"salary":"x"}`)); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown setting: %d", rec.Code)
	}
}

func TestModuleStateIsReadOnceUntilItChanges(t *testing.T) {
	s := newTestServer(t, time.Now())
	ws := s.workspace.(*fakeWorkspaceStore)

	for range 5 {
		fire(t, s, asTutor(http.MethodGet, "/api/payments", ""))
	}
	if ws.reads != 1 {
		t.Errorf("read the switches %d times, want once", ws.reads)
	}
}
