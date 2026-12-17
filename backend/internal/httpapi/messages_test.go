package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/live"
	"github.com/sathvik458/deskbridge/backend/internal/store"
)

type fakeMessageStore struct {
	messages []store.Message
	err      error
}

func (f *fakeMessageStore) CreateMessage(_ context.Context, m store.Message) (store.Message, error) {
	if f.err != nil {
		return store.Message{}, f.err
	}
	m.CreatedAt = fixedNow.Add(time.Duration(len(f.messages)) * time.Second)
	f.messages = append(f.messages, m)
	return m, nil
}

func (f *fakeMessageStore) Announce(_ context.Context, all []store.Message) error {
	for _, m := range all {
		m.Kind = store.MessageKindAnnouncement
		if _, err := f.CreateMessage(context.Background(), m); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeMessageStore) Message(_ context.Context, id string) (store.Message, error) {
	if f.err != nil {
		return store.Message{}, f.err
	}
	for _, m := range f.messages {
		if m.ID == id {
			return m, nil
		}
	}
	return store.Message{}, store.ErrNotFound
}

func (f *fakeMessageStore) ThreadWith(_ context.Context, studentID string, limit int) ([]store.Message, error) {
	if f.err != nil {
		return nil, f.err
	}

	newest := []store.Message{}
	for i := len(f.messages) - 1; i >= 0; i-- {
		if limit > 0 && len(newest) == limit {
			break
		}
		if f.messages[i].StudentID == studentID {
			newest = append(newest, f.messages[i])
		}
	}
	return newest, nil
}

func (f *fakeMessageStore) UnreadFor(_ context.Context, viewerID, studentID string) ([]store.Message, error) {
	if f.err != nil {
		return nil, f.err
	}

	unread := []store.Message{}
	for _, m := range f.messages {
		if m.SenderID != viewerID && m.ReadAt == nil && (studentID == "" || m.StudentID == studentID) {
			unread = append(unread, m)
		}
	}
	return unread, nil
}

func (f *fakeMessageStore) Threads(_ context.Context, _ string) ([]store.Thread, error) {
	if f.err != nil {
		return nil, f.err
	}

	t := store.Thread{StudentID: studentID, Name: "Student"}
	for i, m := range f.messages {
		if m.StudentID != studentID {
			continue
		}
		t.Last = &f.messages[i]
		if m.SenderID == studentID && m.ReadAt == nil {
			t.Unread++
		}
	}
	return []store.Thread{t}, nil
}

func (f *fakeMessageStore) MarkMessageRead(_ context.Context, id, readerID string) (store.Message, error) {
	if f.err != nil {
		return store.Message{}, f.err
	}
	for i, m := range f.messages {
		if m.ID == id {
			if m.SenderID != readerID && m.ReadAt == nil {
				at := fixedNow
				f.messages[i].ReadAt = &at
			}
			return f.messages[i], nil
		}
	}
	return store.Message{}, store.ErrNotFound
}

func (f *fakeMessageStore) MarkThreadRead(_ context.Context, viewerID, studentID string) (int, error) {
	if f.err != nil {
		return 0, f.err
	}

	marked := 0
	for i, m := range f.messages {
		if m.StudentID == studentID && m.SenderID != viewerID && m.ReadAt == nil {
			at := fixedNow
			f.messages[i].ReadAt = &at
			marked++
		}
	}
	return marked, nil
}

func newMessageServer(t *testing.T, messages MessageStore) *Server {
	t.Helper()

	log := discardTestLogger()
	s := NewServer(log, Settings{Version: "test", StartedAt: time.Now(), AllowedOrigin: "http://localhost:5173", SecureCookies: false},
		Stores{
			Devices:   newFakeDeviceStore(),
			Sessions:  &fakeSessionStore{},
			Goals:     newFakeGoalStore(),
			Messages:  messages,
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
	s.now = func() time.Time { return fixedNow }

	return s
}

func sendMessage(t *testing.T, s *Server, body string) messageOut {
	t.Helper()

	rec := send(t, s, http.MethodPost, "/api/messages", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("sending message: status %d, body %s", rec.Code, rec.Body)
	}

	var message messageOut
	if err := json.NewDecoder(rec.Body).Decode(&message); err != nil {
		t.Fatalf("decoding message: %v", err)
	}

	return message
}

// sendAs posts a message as somebody other than the default student.
func sendAs(t *testing.T, s *Server, token, body string) {
	t.Helper()

	req := signedInAs(httptest.NewRequest(http.MethodPost, "/api/messages", strings.NewReader(body)), token)
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	s.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("sending as %s: status %d, body %s", token, rec.Code, rec.Body)
	}
}

func TestSendMessage(t *testing.T) {
	s := newMessageServer(t, &fakeMessageStore{})

	message := sendMessage(t, s, `{"kind":"message","body":"how is revision going?"}`)

	if message.From != "student" || message.Body != "how is revision going?" {
		t.Errorf("message = %+v, want the values sent", message)
	}
	if message.Read {
		t.Error("a new message should be unread")
	}
}

func TestSendHelpRequest(t *testing.T) {
	s := newMessageServer(t, &fakeMessageStore{})

	message := sendMessage(t, s, `{"kind":"help_request","body":"stuck on question 4"}`)

	if message.Kind != store.MessageKindHelp {
		t.Errorf("kind = %q, want %q", message.Kind, store.MessageKindHelp)
	}
}

// The rule reads off the signed-in account now, so the tutor is refused even
// though the request body looks identical to one the student may send.
func TestOnlyTheStudentCanRaiseAHelpRequest(t *testing.T) {
	s := newMessageServer(t, &fakeMessageStore{})

	req := signedInAs(httptest.NewRequest(http.MethodPost, "/api/messages",
		strings.NewReader(`{"kind":"help_request","body":"help me"}`)), helperToken)
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	s.Routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("tutor status = %d, want %d. body: %s", rec.Code, http.StatusBadRequest, rec.Body)
	}

	// ...and the student, signed in, may.
	ok := send(t, s, http.MethodPost, "/api/messages", `{"kind":"help_request","body":"help me"}`)
	if ok.Code != http.StatusCreated {
		t.Errorf("student status = %d, want %d. body: %s", ok.Code, http.StatusCreated, ok.Body)
	}
}

func TestSendMessageRejectsBadInput(t *testing.T) {
	tests := []struct{ name, body string }{
		{"missing body", `{"kind":"message"}`},
		{"blank body", `{"body":"   "}`},
		{"unknown kind", `{"kind":"shout","body":"hello"}`},
		{"unknown field", `{"body":"hello","urgent":true}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := newMessageServer(t, &fakeMessageStore{})

			if rec := send(t, s, http.MethodPost, "/api/messages", tc.body); rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want %d. body: %s", rec.Code, http.StatusBadRequest, rec.Body)
			}
		})
	}
}

func TestKindDefaultsToPlainMessage(t *testing.T) {
	s := newMessageServer(t, &fakeMessageStore{})

	message := sendMessage(t, s, `{"body":"just checking in"}`)

	if message.Kind != store.MessageKindPlain {
		t.Errorf("kind = %q, want %q", message.Kind, store.MessageKindPlain)
	}
}

func TestListMessagesIsNewestFirst(t *testing.T) {
	s := newMessageServer(t, &fakeMessageStore{})

	sendMessage(t, s, `{"body":"first"}`)
	sendMessage(t, s, `{"body":"second"}`)

	rec := send(t, s, http.MethodGet, "/api/messages", "")

	var messages []messageOut
	if err := json.NewDecoder(rec.Body).Decode(&messages); err != nil {
		t.Fatalf("decoding messages: %v", err)
	}

	if len(messages) != 2 {
		t.Fatalf("got %d messages, want 2", len(messages))
	}
	if messages[0].Body != "second" {
		t.Errorf("first message = %q, want the most recent one", messages[0].Body)
	}
}

func TestListMessagesReturnsEmptyArray(t *testing.T) {
	s := newMessageServer(t, &fakeMessageStore{})

	rec := send(t, s, http.MethodGet, "/api/messages", "")

	if got := strings.TrimSpace(rec.Body.String()); got != "[]" {
		t.Errorf("body = %s, want []", got)
	}
}

// "Unread" is relative to whoever is asking: my own messages are never unread to
// me, so the same endpoint serves both sides of the conversation.
func TestUnreadIsWhatTheOtherPersonSent(t *testing.T) {
	s := newMessageServer(t, &fakeMessageStore{})

	sendMessage(t, s, `{"body":"mine, sent as the student"}`)
	sendAs(t, s, helperToken, `{"student_id":"default-student","body":"theirs, sent as the tutor"}`)

	rec := send(t, s, http.MethodGet, "/api/messages/unread", "")

	var messages []messageOut
	if err := json.NewDecoder(rec.Body).Decode(&messages); err != nil {
		t.Fatalf("decoding: %v", err)
	}

	if len(messages) != 1 {
		t.Fatalf("got %d unread, want only what the tutor sent", len(messages))
	}
	if messages[0].SenderID != helperID {
		t.Errorf("unread from %q, want the tutor", messages[0].SenderID)
	}
}

// The mirror image: signed in as the tutor, the student's message is the
// unread one. Same handler, opposite answer.
func TestUnreadFlipsWithWhoIsAsking(t *testing.T) {
	s := newMessageServer(t, &fakeMessageStore{})

	sendMessage(t, s, `{"body":"from the student"}`)
	sendAs(t, s, helperToken, `{"student_id":"default-student","body":"from the tutor"}`)

	req := signedInAs(httptest.NewRequest(http.MethodGet, "/api/messages/unread", nil), helperToken)
	rec := httptest.NewRecorder()
	s.Routes().ServeHTTP(rec, req)

	var messages []messageOut
	if err := json.NewDecoder(rec.Body).Decode(&messages); err != nil {
		t.Fatalf("decoding: %v", err)
	}

	if len(messages) != 1 {
		t.Fatalf("got %d unread, want only what the student sent", len(messages))
	}
	if messages[0].SenderID != studentID {
		t.Errorf("unread from %q, want the student", messages[0].SenderID)
	}
}

func TestMarkMessageRead(t *testing.T) {
	data := &fakeMessageStore{}
	s := newMessageServer(t, data)
	sendAs(t, s, helperToken, `{"student_id":"default-student","body":"hello"}`)

	rec := send(t, s, http.MethodPost, "/api/messages/"+data.messages[0].ID+"/read", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	var read messageOut
	json.NewDecoder(rec.Body).Decode(&read)

	if !read.Read {
		t.Error("message is still unread after marking it")
	}
}

// Marking your own message read would clear it from the other person's unread list
// before they had seen it.
func TestYouCannotMarkYourOwnMessageRead(t *testing.T) {
	data := &fakeMessageStore{}
	s := newMessageServer(t, data)
	mine := sendMessage(t, s, `{"body":"hello"}`)

	rec := send(t, s, http.MethodPost, "/api/messages/"+mine.ID+"/read", "")

	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	if data.messages[0].ReadAt != nil {
		t.Error("the message was marked read anyway")
	}
}

func TestAMessageForAMissingSessionIs400(t *testing.T) {
	s := newMessageServer(t, &fakeMessageStore{err: store.ErrNoSuchSession})

	rec := send(t, s, http.MethodPost, "/api/messages", `{"body":"hi","session_id":"ghost"}`)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestMarkUnknownMessageReadIs404(t *testing.T) {
	s := newMessageServer(t, &fakeMessageStore{})

	if rec := send(t, s, http.MethodPost, "/api/messages/ghost/read", ""); rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestMarkAllRead(t *testing.T) {
	s := newMessageServer(t, &fakeMessageStore{})

	sendAs(t, s, helperToken, `{"student_id":"default-student","body":"one from them"}`)
	sendAs(t, s, helperToken, `{"student_id":"default-student","body":"two from them"}`)
	sendMessage(t, s, `{"body":"mine, already read by definition"}`)

	rec := send(t, s, http.MethodPost, "/api/messages/read", "")

	var body map[string]int
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding: %v", err)
	}

	if body["marked"] != 2 {
		t.Errorf("marked = %d, want 2 (my own message is not mine to read)", body["marked"])
	}
}

func TestMessageStoreFailureBecomes500(t *testing.T) {
	s := newMessageServer(t, &fakeMessageStore{err: errors.New("database is on fire")})

	rec := send(t, s, http.MethodGet, "/api/messages", "")

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if strings.Contains(rec.Body.String(), "on fire") {
		t.Errorf("internal error leaked: %s", rec.Body)
	}
}

func TestTheTutorHasToSayWhichStudent(t *testing.T) {
	s := newMessageServer(t, &fakeMessageStore{})

	if rec := fire(t, s, asTutor(http.MethodPost, "/api/messages", `{"body":"hi"}`)); rec.Code != http.StatusBadRequest {
		t.Errorf("no student: status = %d, want 400", rec.Code)
	}
	if rec := fire(t, s, asTutor(http.MethodPost, "/api/messages", `{"student_id":"stranger","body":"hi"}`)); rec.Code != http.StatusNotFound {
		t.Errorf("someone else's student: status = %d, want 404", rec.Code)
	}
}

// Whatever a student puts in student_id, the message lands in their own thread.
func TestAStudentCannotWriteIntoAnotherThread(t *testing.T) {
	data := &fakeMessageStore{}
	s := newMessageServer(t, data)

	sendMessage(t, s, `{"student_id":"someone-else","body":"hello"}`)

	if data.messages[0].StudentID != studentID {
		t.Errorf("thread = %q, want the sender's own", data.messages[0].StudentID)
	}
}

func TestATimingRequestNeedsAFutureTime(t *testing.T) {
	s := newMessageServer(t, &fakeMessageStore{})

	past := fixedNow.Add(-time.Hour).Format(time.RFC3339)
	far := fixedNow.Add(90 * 24 * time.Hour).Format(time.RFC3339)
	soon := fixedNow.Add(26 * time.Hour).Format(time.RFC3339)

	for _, when := range []string{past, far} {
		if rec := send(t, s, http.MethodPost, "/api/messages", `{"kind":"timing_request","proposed_at":"`+when+`"}`); rec.Code != http.StatusBadRequest {
			t.Errorf("asking for %s: status = %d, want 400", when, rec.Code)
		}
	}

	got := sendMessage(t, s, `{"kind":"timing_request","proposed_at":"`+soon+`"}`)
	if got.ProposedAt == nil || *got.ProposedAt != soon || got.Body == "" {
		t.Errorf("request = %+v, want the time kept and a default line", got)
	}
}

func TestOnlyStudentsAskForTimes(t *testing.T) {
	s := newMessageServer(t, &fakeMessageStore{})

	soon := fixedNow.Add(time.Hour).Format(time.RFC3339)
	rec := fire(t, s, asTutor(http.MethodPost, "/api/messages", `{"student_id":"default-student","kind":"timing_request","proposed_at":"`+soon+`"}`))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestAnAnnouncementReachesEveryStudent(t *testing.T) {
	data := &fakeMessageStore{}
	s := newMessageServer(t, data)

	rec := fire(t, s, asTutor(http.MethodPost, "/api/announcements", `{"body":"No class on Friday"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if len(data.messages) != 1 || data.messages[0].Kind != store.MessageKindAnnouncement {
		t.Errorf("messages = %+v, want one announcement in the student's thread", data.messages)
	}

	if rec := fire(t, s, asTutor(http.MethodPost, "/api/announcements", `{"body":"x","students":["stranger"]}`)); rec.Code != http.StatusBadRequest {
		t.Errorf("stranger: status = %d, want 400", rec.Code)
	}
	if rec := fire(t, s, asStudent(http.MethodPost, "/api/announcements", `{"body":"x"}`)); rec.Code != http.StatusForbidden {
		t.Errorf("student: status = %d, want 403", rec.Code)
	}
}

func TestThreadsShowWhoIsWaiting(t *testing.T) {
	s := newMessageServer(t, &fakeMessageStore{})
	sendMessage(t, s, `{"body":"are we on today?"}`)

	rec := fire(t, s, asTutor(http.MethodGet, "/api/threads", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}

	got := readJSON[[]threadOut](t, rec)
	if len(got) != 1 || got[0].Unread != 1 || got[0].Last == nil || got[0].Last.Body != "are we on today?" {
		t.Errorf("threads = %+v", got)
	}
}
