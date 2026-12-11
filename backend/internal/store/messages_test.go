package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

const supporterID = "default-supporter"

func sendTestMessage(t *testing.T, s *Store, id, sender, kind, body string) Message {
	t.Helper()

	m, err := s.CreateMessage(context.Background(), Message{
		ID: id, StudentID: testUserID, SenderID: sender, Kind: kind, Body: body,
	})
	if err != nil {
		t.Fatalf("CreateMessage(%s) returned an unexpected error: %v", id, err)
	}

	return m
}

// addSecondStudent gives a test a second thread to keep apart from the first.
func addSecondStudent(t *testing.T, s *Store) string {
	t.Helper()

	e, err := s.AddStudent(context.Background(), Enrolment{
		Student: User{ID: "s2", Username: "mira", DisplayName: "Mira"},
		TutorID: supporterID, Currency: "INR", JoinedOn: "2026-08-01",
	}, "hash", testClock.Add(time.Hour))
	if err != nil {
		t.Fatalf("adding a second student: %v", err)
	}

	return e.Student.ID
}

func TestCreateAndReadMessage(t *testing.T) {
	s := newTestStore(t)

	created := sendTestMessage(t, s, "m1", testUserID, MessageKindHelp, "stuck on question 4")

	if created.IsRead() || !created.FromStudent() {
		t.Errorf("created = %+v, want unread and from the student", created)
	}
	if !created.CreatedAt.Equal(testClock) {
		t.Errorf("CreatedAt = %s, want %s", created.CreatedAt, testClock)
	}
}

func TestAThreadIsNewestFirstAndRespectsTheLimit(t *testing.T) {
	s := newTestStore(t)

	for i, body := range []string{"one", "two", "three"} {
		s.setClock(testClock.Add(time.Duration(i) * time.Minute))
		sendTestMessage(t, s, body, testUserID, MessageKindPlain, body)
	}

	got, err := s.ThreadWith(context.Background(), testUserID, 2)
	if err != nil {
		t.Fatalf("ThreadWith() returned: %v", err)
	}
	if len(got) != 2 || got[0].Body != "three" {
		t.Errorf("thread = %+v, want the newest two", got)
	}
}

func TestThreadsDoNotMix(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	other := addSecondStudent(t, s)

	sendTestMessage(t, s, "m1", testUserID, MessageKindPlain, "mine")
	if _, err := s.CreateMessage(ctx, Message{ID: "m2", StudentID: other, SenderID: other, Kind: MessageKindPlain, Body: "theirs"}); err != nil {
		t.Fatalf("CreateMessage() returned: %v", err)
	}

	got, err := s.ThreadWith(ctx, testUserID, 0)
	if err != nil {
		t.Fatalf("ThreadWith() returned: %v", err)
	}
	if len(got) != 1 || got[0].Body != "mine" {
		t.Errorf("thread = %+v, want only the first student's line", got)
	}

	// The tutor's catch-all unread still sees both.
	all, err := s.UnreadFor(ctx, supporterID, "")
	if err != nil {
		t.Fatalf("UnreadFor() returned: %v", err)
	}
	if len(all) != 2 {
		t.Errorf("tutor unread = %d, want 2", len(all))
	}

	// ...and the student sees nothing from the other thread.
	mine, err := s.UnreadFor(ctx, testUserID, testUserID)
	if err != nil {
		t.Fatalf("UnreadFor() returned: %v", err)
	}
	if len(mine) != 0 {
		t.Errorf("student unread = %+v, want none", mine)
	}
}

func TestATimingRequestKeepsItsTime(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	when := testClock.Add(26 * time.Hour)

	_, err := s.CreateMessage(ctx, Message{
		ID: "m1", StudentID: testUserID, SenderID: testUserID, Kind: MessageKindTiming,
		Body: "Could we do tomorrow?", ProposedAt: &when,
	})
	if err != nil {
		t.Fatalf("CreateMessage() returned: %v", err)
	}

	got, err := s.Message(ctx, "m1")
	if err != nil {
		t.Fatalf("Message() returned: %v", err)
	}
	if got.ProposedAt == nil || !got.ProposedAt.Equal(when) {
		t.Errorf("ProposedAt = %v, want %s", got.ProposedAt, when)
	}

	// The schema refuses a time on anything that is not a timing request.
	_, err = s.CreateMessage(ctx, Message{
		ID: "m2", StudentID: testUserID, SenderID: testUserID, Kind: MessageKindPlain, Body: "hi", ProposedAt: &when,
	})
	if err == nil {
		t.Error("a plain message with a proposed time was accepted")
	}
}

func TestAnnounceWritesEveryThreadOrNone(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	other := addSecondStudent(t, s)

	err := s.Announce(ctx, []Message{
		{ID: "a1", StudentID: testUserID, SenderID: supporterID, Body: "No class Friday"},
		{ID: "a2", StudentID: other, SenderID: supporterID, Body: "No class Friday"},
	})
	if err != nil {
		t.Fatalf("Announce() returned: %v", err)
	}

	got, _ := s.ThreadWith(ctx, other, 0)
	if len(got) != 1 || got[0].Kind != MessageKindAnnouncement {
		t.Errorf("second thread = %+v, want the announcement", got)
	}

	err = s.Announce(ctx, []Message{
		{ID: "a3", StudentID: testUserID, SenderID: supporterID, Body: "x"},
		{ID: "a4", StudentID: "nobody", SenderID: supporterID, Body: "x"},
	})
	if err == nil {
		t.Fatal("Announce() to a missing student succeeded")
	}
	if _, err := s.Message(ctx, "a3"); !errors.Is(err, ErrNotFound) {
		t.Errorf("half an announcement was kept: %v", err)
	}
}

func TestThreadsPutTheWaitingFirst(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	other := addSecondStudent(t, s)

	if _, err := s.CreateMessage(ctx, Message{ID: "m1", StudentID: other, SenderID: supporterID, Kind: MessageKindPlain, Body: "newer, but answered"}); err != nil {
		t.Fatal(err)
	}
	s.setClock(testClock.Add(-time.Hour))
	sendTestMessage(t, s, "m2", testUserID, MessageKindHelp, "older, still waiting")

	got, err := s.Threads(ctx, supporterID)
	if err != nil {
		t.Fatalf("Threads() returned: %v", err)
	}
	if len(got) != 2 || got[0].StudentID != testUserID || got[0].Unread != 1 {
		t.Errorf("threads = %+v, want the waiting student first", got)
	}
}

func TestMarkingReadTwiceKeepsTheFirstTimestamp(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	sendTestMessage(t, s, "m1", testUserID, MessageKindPlain, "hello")

	first := testClock.Add(5 * time.Minute)
	s.setClock(first)
	if _, err := s.MarkMessageRead(ctx, "m1", supporterID); err != nil {
		t.Fatalf("first MarkMessageRead() returned: %v", err)
	}

	s.setClock(testClock.Add(time.Hour))
	again, err := s.MarkMessageRead(ctx, "m1", supporterID)
	if err != nil {
		t.Fatalf("second MarkMessageRead() returned: %v", err)
	}
	if again.ReadAt == nil || !again.ReadAt.Equal(first) {
		t.Errorf("ReadAt = %v, want it unchanged at %s", again.ReadAt, first)
	}
}

func TestYouCannotMarkYourOwnMessageRead(t *testing.T) {
	s := newTestStore(t)
	sendTestMessage(t, s, "m1", testUserID, MessageKindPlain, "hello")

	still, err := s.MarkMessageRead(context.Background(), "m1", testUserID)
	if err != nil {
		t.Fatalf("MarkMessageRead() returned: %v", err)
	}
	if still.IsRead() {
		t.Error("the sender marked their own message read")
	}
}

func TestMarkUnknownMessageRead(t *testing.T) {
	s := newTestStore(t)

	if _, err := s.MarkMessageRead(context.Background(), "ghost", supporterID); !errors.Is(err, ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
}

func TestMarkThreadReadOnlyTouchesTheOtherSide(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	sendTestMessage(t, s, "m1", testUserID, MessageKindPlain, "one")
	sendTestMessage(t, s, "m2", testUserID, MessageKindHelp, "two")
	sendTestMessage(t, s, "m3", supporterID, MessageKindPlain, "mine")

	marked, err := s.MarkThreadRead(ctx, supporterID, testUserID)
	if err != nil {
		t.Fatalf("MarkThreadRead() returned: %v", err)
	}
	if marked != 2 {
		t.Errorf("marked = %d, want 2", marked)
	}

	again, _ := s.MarkThreadRead(ctx, supporterID, testUserID)
	if again != 0 {
		t.Errorf("second sweep marked %d, want 0", again)
	}
}

func TestMessageRejectsUnknownKind(t *testing.T) {
	s := newTestStore(t)

	_, err := s.CreateMessage(context.Background(), Message{
		ID: "m1", StudentID: testUserID, SenderID: testUserID, Kind: "shout", Body: "hello",
	})
	if err == nil {
		t.Error("CreateMessage() accepted an unknown kind")
	}
}

func TestAMessageForASessionThatIsNotThere(t *testing.T) {
	s := newTestStore(t)
	ghost := "no-such-session"

	_, err := s.CreateMessage(context.Background(), Message{
		ID: "m1", StudentID: testUserID, SenderID: testUserID, SessionID: &ghost, Kind: MessageKindPlain, Body: "hi",
	})
	if !errors.Is(err, ErrNoSuchSession) {
		t.Errorf("error = %v, want ErrNoSuchSession", err)
	}
}
