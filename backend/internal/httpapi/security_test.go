package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/store"
)

const (
	miraID    = "mira"
	miraToken = "test-token-mira"
)

// classmateLogins adds a second student, Mira, beside the two seeded people.
type classmateLogins struct{ *fakeLoginStore }

func (l classmateLogins) WhoIs(ctx context.Context, token string) (store.User, store.Login, error) {
	if token == miraToken {
		return store.User{ID: miraID, Username: "mira", DisplayName: "Mira", Role: store.RoleStudent}, store.Login{Token: token, UserID: miraID}, nil
	}
	return l.fakeLoginStore.WhoIs(ctx, token)
}

func newClassmateServer(t *testing.T) *Server {
	t.Helper()

	s := newTestServer(t, time.Now())
	s.logins = classmateLogins{newFakeLoginStore()}
	roster := s.roster.(*fakeRosterStore)
	roster.rows[miraID] = store.Enrolment{
		Student: store.User{ID: miraID, Username: "mira", DisplayName: "Mira", Role: store.RoleStudent},
		TutorID: helperID, Currency: "INR", JoinedOn: "2026-06-01", Claimed: true,
	}
	return s
}

func asMira(method, path string) *http.Request {
	return signedInAs(httptest.NewRequest(method, path, nil), miraToken)
}

func uploadAs(t *testing.T, s *Server, token, name string) fileResponse {
	t.Helper()

	payload, contentType := uploadBody(t, name, "", "hello")
	req := signedInAs(httptest.NewRequest(http.MethodPost, "/api/files", payload), token)
	req.Header.Set("Content-Type", contentType)

	rec := fire(t, s, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload as %s: %d %s", token, rec.Code, rec.Body)
	}
	return readJSON[fileResponse](t, rec)
}

func TestOneStudentsFilesStayBetweenThemAndTheTutor(t *testing.T) {
	s := newClassmateServer(t)
	mine := uploadAs(t, s, studentToken, "my-homework.txt")
	shared := uploadAs(t, s, helperToken, "worksheet.txt")

	seen := readJSON[[]fileResponse](t, fire(t, s, asMira(http.MethodGet, "/api/files")))
	if len(seen) != 1 || seen[0].ID != shared.ID {
		t.Errorf("Mira sees %+v, want only the tutor's worksheet", seen)
	}

	for _, req := range []*http.Request{
		asMira(http.MethodGet, "/api/files/"+mine.ID+"/download"),
		asMira(http.MethodPost, "/api/files/"+mine.ID+"/verify"),
		asMira(http.MethodDelete, "/api/files/"+mine.ID),
	} {
		if rec := fire(t, s, req); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s by Mira: %d, want 404", req.Method, req.URL.Path, rec.Code)
		}
	}

	if rec := fire(t, s, asMira(http.MethodDelete, "/api/files/"+shared.ID)); rec.Code != http.StatusForbidden {
		t.Errorf("Mira deleting the tutor's file: %d, want 403", rec.Code)
	}

	if got := readJSON[[]fileResponse](t, fire(t, s, asTutor(http.MethodGet, "/api/files", ""))); len(got) != 2 {
		t.Errorf("tutor sees %d files, want both", len(got))
	}
}

func TestAStudentOnlySeesTheirOwnDevices(t *testing.T) {
	s := newClassmateServer(t)
	theirs := miraID
	s.devices.(*fakeDeviceStore).devices["phone"] = store.Device{ID: "phone", UserID: &theirs, Name: "Mira's phone", Kind: "phone"}

	if got := readJSON[[]deviceResponse](t, fire(t, s, asStudent(http.MethodGet, "/api/devices", ""))); len(got) != 0 {
		t.Errorf("student sees %+v, want none of Mira's", got)
	}
	if rec := fire(t, s, asStudent(http.MethodGet, "/api/devices/phone", "")); rec.Code != http.StatusNotFound {
		t.Errorf("student reading Mira's device: %d, want 404", rec.Code)
	}
	if rec := fire(t, s, asStudent(http.MethodPost, "/api/devices/phone/heartbeat", "")); rec.Code != http.StatusNotFound {
		t.Errorf("student keeping Mira's phone online: %d, want 404", rec.Code)
	}
}

// An HTML "note" would run as the app's own origin if it were shown in the page.
func TestRiskyNotesAreDownloadedNotShown(t *testing.T) {
	s, classes, _ := newClassServer(t)
	meeting := liveClass(t, s, classes)

	risky := readJSON[materialOut](t, upload(t, s, meeting, "trap.html", "<script>alert(1)</script>"))
	rec := fire(t, s, asStudent(http.MethodGet, "/api/materials/"+risky.ID+"/view", ""))
	if ct := rec.Header().Get("Content-Type"); ct != "application/octet-stream" {
		t.Errorf("html note served as %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); len(cd) < 10 || cd[:10] != "attachment" {
		t.Errorf("html note disposition %q, want attachment", cd)
	}

	pdf := readJSON[materialOut](t, upload(t, s, meeting, "notes.pdf", "%PDF-1.4"))
	rec = fire(t, s, asStudent(http.MethodGet, "/api/materials/"+pdf.ID+"/view", ""))
	if cd := rec.Header().Get("Content-Disposition"); len(cd) < 6 || cd[:6] != "inline" {
		t.Errorf("pdf disposition %q, want inline", cd)
	}
}

func TestARecordingTypeIsCleanedBeforeItIsStored(t *testing.T) {
	for in, want := range map[string]string{
		"video/webm;codecs=vp9,opus":  "video/webm;codecs=vp9,opus",
		"VIDEO/MP4":                   "video/mp4",
		"video/webm;charset=<script>": "video/webm",
	} {
		got, ok := cleanPlayable(in)
		if !ok || got != want {
			t.Errorf("cleanPlayable(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	if _, ok := cleanPlayable("text/html"); ok {
		t.Error("text/html passed as a recording")
	}
}

func TestBookingTheSameTimeTwiceIsRefused(t *testing.T) {
	s, _, messages := newClassServer(t)

	when := fixedNow.Add(26 * time.Hour).Truncate(time.Hour)
	sendMessage(t, s, `{"kind":"timing_request","proposed_at":"`+when.Format(time.RFC3339)+`"}`)
	id := messages.messages[0].ID

	if rec := fire(t, s, asTutor(http.MethodPost, "/api/messages/"+id+"/accept", `{"zone":"UTC"}`)); rec.Code != http.StatusCreated {
		t.Fatalf("first booking: %d %s", rec.Code, rec.Body)
	}
	if rec := fire(t, s, asTutor(http.MethodPost, "/api/messages/"+id+"/accept", `{"zone":"UTC"}`)); rec.Code != http.StatusConflict {
		t.Errorf("second booking: %d, want 409", rec.Code)
	}
}

func TestAnAnnouncementReachesEachStudentOnce(t *testing.T) {
	data := &fakeMessageStore{}
	s := newMessageServer(t, data)

	fire(t, s, asTutor(http.MethodPost, "/api/announcements", `{"body":"hi","students":["default-student","default-student"]}`))
	if len(data.messages) != 1 {
		t.Errorf("%d messages, want 1", len(data.messages))
	}
}
