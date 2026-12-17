package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/live"
	"github.com/sathvik458/deskbridge/backend/internal/vault"
)

func newTestVault(t *testing.T) *vault.Vault {
	t.Helper()

	v, err := vault.Open(t.TempDir())
	if err != nil {
		t.Fatalf("opening the test vault: %v", err)
	}

	return v
}

func newTestServer(t *testing.T, startedAt time.Time) *Server {
	t.Helper()
	return newTestServerWithStore(t, startedAt, newFakeDeviceStore())
}

func newTestServerWithStore(t *testing.T, startedAt time.Time, devices DeviceStore) *Server {
	t.Helper()
	return newTestServerWithStores(t, startedAt, devices, &fakeSessionStore{})
}

func newTestServerWithStores(t *testing.T, startedAt time.Time, devices DeviceStore, sessions SessionStore) *Server {
	t.Helper()
	return newTestServerWithAll(t, startedAt, devices, sessions, newFakeGoalStore())
}

func newTestServerWithAll(t *testing.T, startedAt time.Time, devices DeviceStore, sessions SessionStore, goals GoalStore) *Server {
	t.Helper()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	return NewServer(log, Settings{Version: "test", StartedAt: startedAt, AllowedOrigin: "http://localhost:5173", SecureCookies: false},
		Stores{
			Devices:   devices,
			Sessions:  sessions,
			Goals:     goals,
			Messages:  &fakeMessageStore{},
			Files:     newFakeFileStore(),
			Board:     newFakeBoardStore(),
			Users:     newFakeUserStore(),
			Logins:    newFakeLoginStore(),
			Insights:  newFakeInsightStore(),
			Focus:     newFakeFocusStore(),
			Notices:   newFakeNoticeStore(),
			Roster:    newFakeRosterStore(),
			Classes:   newFakeClassStore(),
			Materials: newFakeMaterialStore(),
			Payments:  newFakePaymentStore(),
			Workspace: newFakeWorkspaceStore(),
			Classwork: newFakeClassworkStore(),
		}, newTestVault(t), live.NewFeed(log))
}

func newTestServerWithFeed(t *testing.T, feed *live.Feed) *Server {
	t.Helper()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	return NewServer(log, Settings{Version: "test", StartedAt: time.Now(), AllowedOrigin: "http://localhost:5173", SecureCookies: false},
		Stores{
			Devices:   newFakeDeviceStore(),
			Sessions:  &fakeSessionStore{},
			Goals:     newFakeGoalStore(),
			Messages:  &fakeMessageStore{},
			Files:     newFakeFileStore(),
			Board:     newFakeBoardStore(),
			Users:     newFakeUserStore(),
			Logins:    newFakeLoginStore(),
			Insights:  newFakeInsightStore(),
			Focus:     newFakeFocusStore(),
			Notices:   newFakeNoticeStore(),
			Roster:    newFakeRosterStore(),
			Classes:   newFakeClassStore(),
			Materials: newFakeMaterialStore(),
			Payments:  newFakePaymentStore(),
			Workspace: newFakeWorkspaceStore(),
			Classwork: newFakeClassworkStore(),
		}, newTestVault(t), feed)
}

// Signed in by default: nearly every test is about a handler, not about the gate,
// and the gate has its own tests in auth_test.go.
func doRequest(t *testing.T, s *Server, method, path string) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	s.Routes().ServeHTTP(rec, signedIn(httptest.NewRequest(method, path, nil)))

	return rec
}

func newAuthServer(t *testing.T, people UserStore, logins LoginStore) *Server {
	t.Helper()

	log := discardTestLogger()

	return NewServer(log, Settings{Version: "test", StartedAt: time.Now(), AllowedOrigin: "http://localhost:5173", SecureCookies: false},
		Stores{
			Devices:   newFakeDeviceStore(),
			Sessions:  &fakeSessionStore{},
			Goals:     newFakeGoalStore(),
			Messages:  &fakeMessageStore{},
			Files:     newFakeFileStore(),
			Board:     newFakeBoardStore(),
			Users:     people,
			Logins:    logins,
			Insights:  newFakeInsightStore(),
			Focus:     newFakeFocusStore(),
			Notices:   newFakeNoticeStore(),
			Roster:    newFakeRosterStore(),
			Classes:   newFakeClassStore(),
			Materials: newFakeMaterialStore(),
			Payments:  newFakePaymentStore(),
			Workspace: newFakeWorkspaceStore(),
			Classwork: newFakeClassworkStore(),
		}, newTestVault(t), live.NewFeed(log))
}

func TestHealthReturnsOK(t *testing.T) {
	s := newTestServer(t, time.Now())

	rec := doRequest(t, s, http.MethodGet, "/health")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want %q", ct, "application/json")
	}

	var body healthResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding body: %v", err)
	}

	if body.Status != "ok" {
		t.Errorf("status field = %q, want %q", body.Status, "ok")
	}
}

func TestStatusReportsUptime(t *testing.T) {
	startedAt := time.Now().Add(-90 * time.Second)
	s := newTestServer(t, startedAt)

	rec := doRequest(t, s, http.MethodGet, "/api/status")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	var body statusResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding body: %v", err)
	}

	if body.Version != "test" {
		t.Errorf("version = %q, want %q", body.Version, "test")
	}

	if body.UptimeSeconds < 89 || body.UptimeSeconds > 92 {
		t.Errorf("uptime_seconds = %d, want roughly 90", body.UptimeSeconds)
	}

	if body.Uptime != "1m30s" {
		t.Errorf("uptime = %q, want %q", body.Uptime, "1m30s")
	}

	if body.GoVersion == "" {
		t.Error("go_version is empty")
	}
}

func TestUnknownRouteReturns404(t *testing.T) {
	s := newTestServer(t, time.Now())

	rec := doRequest(t, s, http.MethodGet, "/api/does-not-exist")

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestWrongMethodIsRejected(t *testing.T) {
	s := newTestServer(t, time.Now())

	rec := doRequest(t, s, http.MethodPost, "/health")

	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusMethodNotAllowed)
	}
}
