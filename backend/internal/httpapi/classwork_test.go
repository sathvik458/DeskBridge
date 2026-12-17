package httpapi

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/live"
	"github.com/sathvik458/deskbridge/backend/internal/store"
)

func newClassworkServer(t *testing.T) (*Server, *fakeClassworkStore, *fakeMessageStore) {
	t.Helper()

	s := newTestServer(t, time.Now())
	work, messages := newFakeClassworkStore(), &fakeMessageStore{}
	s.classwork, s.messages = work, messages
	s.now = func() time.Time { return fixedNow }
	return s, work, messages
}

func due(h int) string {
	return fixedNow.Add(time.Duration(h) * time.Hour).Format(time.RFC3339)
}

const twoQuestions = `[
	{"kind":"choice","prompt":"2 + 2?","choices":["3","4","5"],"correct":[1],"points":2},
	{"kind":"long","prompt":"Explain why.","points":5}
]`

func addTest(t *testing.T, s *Server, extra string) assessmentOut {
	t.Helper()

	body := `{"kind":"test","title":"Chapter 4 test","due_at":"` + due(24) + `","minutes":30,"results":"on_submit",` +
		extra + `"questions":` + twoQuestions + `}`
	rec := fire(t, s, asTutor(http.MethodPost, "/api/classwork", body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("creating: %d %s", rec.Code, rec.Body)
	}
	a := readJSON[assessmentOut](t, rec)

	if rec := fire(t, s, asTutor(http.MethodPost, "/api/classwork/"+a.ID+"/publish", "")); rec.Code != http.StatusOK {
		t.Fatalf("publishing: %d %s", rec.Code, rec.Body)
	}
	return a
}

func startAs(t *testing.T, s *Server, id string) attemptOut {
	t.Helper()
	rec := fire(t, s, asStudent(http.MethodPost, "/api/classwork/"+id+"/start", ""))
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("starting: %d %s", rec.Code, rec.Body)
	}
	return readJSON[attemptOut](t, rec)
}

func answer(t *testing.T, s *Server, attempt, question, body string) *httptest.ResponseRecorder {
	t.Helper()
	return fire(t, s, asStudent(http.MethodPut, "/api/attempts/"+attempt+"/answers/"+question, body))
}

func TestBadQuestionsAreRefused(t *testing.T) {
	for name, qs := range map[string]string{
		"two right for one":  `[{"kind":"choice","prompt":"?","choices":["a","b"],"correct":[0,1],"points":1}]`,
		"no right for multi": `[{"kind":"multi","prompt":"?","choices":["a","b"],"correct":[],"points":1}]`,
		"key out of range":   `[{"kind":"choice","prompt":"?","choices":["a","b"],"correct":[5],"points":1}]`,
		"one choice":         `[{"kind":"choice","prompt":"?","choices":["a"],"correct":[0],"points":1}]`,
		"blank prompt":       `[{"kind":"short","prompt":"  ","points":1}]`,
		"odd kind":           `[{"kind":"essay","prompt":"?","points":1}]`,
		"negative points":    `[{"kind":"long","prompt":"?","points":-1}]`,
	} {
		t.Run(name, func(t *testing.T) {
			s, _, _ := newClassworkServer(t)
			body := `{"kind":"test","title":"x","questions":` + qs + `}`
			if rec := fire(t, s, asTutor(http.MethodPost, "/api/classwork", body)); rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400. %s", rec.Code, rec.Body)
			}
		})
	}
}

func TestTestsHaveNoLateWindow(t *testing.T) {
	s, _, _ := newClassworkServer(t)
	body := `{"kind":"test","title":"x","due_at":"` + due(2) + `","late_until":"` + due(4) + `"}`
	if rec := fire(t, s, asTutor(http.MethodPost, "/api/classwork", body)); rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestPublishingNeedsADueTimeAndSomethingToAnswer(t *testing.T) {
	s, _, messages := newClassworkServer(t)

	empty := readJSON[assessmentOut](t, fire(t, s, asTutor(http.MethodPost, "/api/classwork", `{"kind":"assignment","title":"x","due_at":"`+due(5)+`"}`)))
	if rec := fire(t, s, asTutor(http.MethodPost, "/api/classwork/"+empty.ID+"/publish", "")); rec.Code != http.StatusBadRequest {
		t.Errorf("nothing to answer: %d", rec.Code)
	}

	past := readJSON[assessmentOut](t, fire(t, s, asTutor(http.MethodPost, "/api/classwork", `{"kind":"assignment","title":"x","due_at":"`+due(-1)+`","questions":`+twoQuestions+`}`)))
	if rec := fire(t, s, asTutor(http.MethodPost, "/api/classwork/"+past.ID+"/publish", "")); rec.Code != http.StatusBadRequest {
		t.Errorf("due in the past: %d", rec.Code)
	}

	addTest(t, s, "")
	if len(messages.messages) != 1 || !strings.Contains(messages.messages[0].Body, "New test: Chapter 4 test") {
		t.Errorf("announcement = %+v", messages.messages)
	}
}

func TestATestStaysClosedUntilTheStudentStarts(t *testing.T) {
	s, _, _ := newClassworkServer(t)
	a := addTest(t, s, "")

	got := readJSON[assessmentOut](t, fire(t, s, asStudent(http.MethodGet, "/api/classwork/"+a.ID, "")))
	if got.Status != "assigned" || len(got.Questions) != 0 {
		t.Errorf("before starting: status %q, %d questions shown", got.Status, len(got.Questions))
	}

	startAs(t, s, a.ID)
	got = readJSON[assessmentOut](t, fire(t, s, asStudent(http.MethodGet, "/api/classwork/"+a.ID, "")))
	if len(got.Questions) != 2 {
		t.Fatalf("after starting: %d questions", len(got.Questions))
	}
	for _, q := range got.Questions {
		if q.Correct != nil || q.Accepted != nil {
			t.Errorf("the answer key went to the student: %+v", q)
		}
	}
}

func TestTheClockIsTheServers(t *testing.T) {
	s, _, _ := newClassworkServer(t)
	a := addTest(t, s, "")

	first := startAs(t, s, a.ID)
	if first.DeadlineAt == nil || *first.DeadlineAt != fixedNow.Add(30*time.Minute).Format(time.RFC3339) {
		t.Errorf("deadline = %v, want 30 minutes from the start", first.DeadlineAt)
	}

	s.now = func() time.Time { return fixedNow.Add(10 * time.Minute) }
	again := startAs(t, s, a.ID)
	if again.ID != first.ID || *again.DeadlineAt != *first.DeadlineAt {
		t.Errorf("starting again moved the clock: %+v", again)
	}
}

func TestHandingInMarksChoicesAndWaitsForWriting(t *testing.T) {
	s, _, _ := newClassworkServer(t)
	a := addTest(t, s, "")
	at := startAs(t, s, a.ID)
	q := a.Questions

	if rec := answer(t, s, at.ID, q[0].ID, `{"picked":[7]}`); rec.Code != http.StatusBadRequest {
		t.Errorf("a choice that isn't there: %d", rec.Code)
	}
	if rec := answer(t, s, at.ID, q[0].ID, `{"text":"4"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("text for a choice question: %d", rec.Code)
	}
	answer(t, s, at.ID, q[0].ID, `{"picked":[1]}`)
	answer(t, s, at.ID, q[1].ID, `{"text":"Because two pairs make four."}`)

	rec := fire(t, s, asStudent(http.MethodPost, "/api/attempts/"+at.ID+"/submit", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("submit: %d %s", rec.Code, rec.Body)
	}
	if done := readJSON[attemptOut](t, rec); done.Score != nil {
		t.Errorf("score %v shown before the essay is marked", *done.Score)
	}

	if rec := answer(t, s, at.ID, q[0].ID, `{"picked":[0]}`); rec.Code != http.StatusConflict {
		t.Errorf("answering after hand-in: %d", rec.Code)
	}

	results := readJSON[[]rosterRow](t, fire(t, s, asTutor(http.MethodGet, "/api/classwork/"+a.ID+"/results", "")))
	if len(results) != 1 || results[0].Status != "turned_in" {
		t.Fatalf("results = %+v", results)
	}

	if rec := fire(t, s, asTutor(http.MethodPost, "/api/attempts/"+at.ID+"/grade", `{"finish":true}`)); rec.Code != http.StatusConflict {
		t.Errorf("finishing with the essay unmarked: %d", rec.Code)
	}
	if rec := fire(t, s, asTutor(http.MethodPost, "/api/attempts/"+at.ID+"/grade", `{"marks":[{"question_id":"`+q[1].ID+`","points":9}]}`)); rec.Code != http.StatusBadRequest {
		t.Errorf("more than the question is worth: %d", rec.Code)
	}

	rec = fire(t, s, asTutor(http.MethodPost, "/api/attempts/"+at.ID+"/grade",
		`{"marks":[{"question_id":"`+q[1].ID+`","points":4,"note":"good"}],"feedback":"Well done","finish":true}`))
	if got := readJSON[attemptOut](t, rec); got.Score == nil || *got.Score != 6 {
		t.Fatalf("graded = %+v, want 6", got)
	}

	mine := readJSON[assessmentOut](t, fire(t, s, asStudent(http.MethodGet, "/api/classwork/"+a.ID, "")))
	if mine.Status != "graded" || mine.Attempt.Score == nil || *mine.Attempt.Score != 6 {
		t.Errorf("student sees %+v", mine)
	}
}

func TestManualResultsWaitForRelease(t *testing.T) {
	s, _, _ := newClassworkServer(t)
	a := addTest(t, s, `"results":"manual",`)
	at := startAs(t, s, a.ID)
	answer(t, s, at.ID, a.Questions[0].ID, `{"picked":[1]}`)
	fire(t, s, asStudent(http.MethodPost, "/api/attempts/"+at.ID+"/submit", ""))

	// The essay was left blank, so the machine could finish the marking by itself.
	got := readJSON[assessmentOut](t, fire(t, s, asStudent(http.MethodGet, "/api/classwork/"+a.ID, "")))
	if got.Attempt.Score != nil || got.Status != "turned_in" {
		t.Errorf("before release: %+v", got.Attempt)
	}

	fire(t, s, asTutor(http.MethodPost, "/api/classwork/"+a.ID+"/release", ""))
	got = readJSON[assessmentOut](t, fire(t, s, asStudent(http.MethodGet, "/api/classwork/"+a.ID, "")))
	if got.Attempt.Score == nil || *got.Attempt.Score != 2 {
		t.Errorf("after release: %+v", got.Attempt)
	}
}

func TestLeavingTooOftenHandsTheTestIn(t *testing.T) {
	s, _, _ := newClassworkServer(t)
	a := addTest(t, s, `"max_leaves":2,`)
	at := startAs(t, s, a.ID)

	for i, want := range []bool{false, false, true} {
		rec := fire(t, s, asStudent(http.MethodPost, "/api/attempts/"+at.ID+"/events", `{"kind":"left"}`))
		got := readJSON[map[string]any](t, rec)
		if got["submitted"] != want {
			t.Errorf("leave %d: %v", i+1, got)
		}
	}

	done := readJSON[attemptOut](t, fire(t, s, asTutor(http.MethodGet, "/api/attempts/"+at.ID, "")))
	if done.SubmittedAt == nil || !done.Auto || done.Leaves != 3 {
		t.Errorf("attempt = %+v", done)
	}
	if len(done.Events) != 4 || done.Events[3].Kind != "auto_submit" {
		t.Errorf("events = %+v", done.Events)
	}
}

func TestAnswersStopWhenTheTimeIsUp(t *testing.T) {
	s, work, _ := newClassworkServer(t)
	a := addTest(t, s, "")
	at := startAs(t, s, a.ID)
	answer(t, s, at.ID, a.Questions[0].ID, `{"picked":[1]}`)

	// Inside the grace period the last answer still lands.
	s.now = func() time.Time { return fixedNow.Add(30*time.Minute + 20*time.Second) }
	if rec := answer(t, s, at.ID, a.Questions[0].ID, `{"picked":[1]}`); rec.Code != http.StatusNoContent {
		t.Errorf("inside the grace: %d", rec.Code)
	}

	s.now = func() time.Time { return fixedNow.Add(31 * time.Minute) }
	if rec := answer(t, s, at.ID, a.Questions[0].ID, `{"picked":[0]}`); rec.Code != http.StatusConflict {
		t.Errorf("after time: %d", rec.Code)
	}
	if work.attempts[at.ID].SubmittedAt == nil || !work.attempts[at.ID].Auto {
		t.Error("the overdue test was not handed in")
	}
}

func TestTheSweepHandsInAbandonedTestsAndReminds(t *testing.T) {
	s, work, _ := newClassworkServer(t)
	feed := live.NewFeed(discardTestLogger())
	s.feed = feed
	mail, stop := feed.Watch(studentID)
	defer stop()

	a := addTest(t, s, "")
	at := startAs(t, s, a.ID)

	s.now = func() time.Time { return fixedNow.Add(40 * time.Minute) }
	s.SweepClasswork(context.Background(), s.now())
	if work.attempts[at.ID].SubmittedAt == nil {
		t.Fatal("the abandoned test was not handed in")
	}

	b := addTest(t, s, "")
	s.SweepClasswork(context.Background(), s.now())
	s.SweepClasswork(context.Background(), s.now())

	reminders := 0
	for len(mail) > 0 {
		if e := <-mail; e.Kind == live.ClassworkDue && e.Body["assessment_id"] == b.ID {
			reminders++
		}
	}
	if reminders != 1 {
		t.Errorf("%d reminders for the open test, want exactly 1", reminders)
	}
}

func TestAssignmentsCanBeUnsubmittedTestsCannot(t *testing.T) {
	s, _, _ := newClassworkServer(t)

	body := `{"kind":"assignment","title":"Essay","due_at":"` + due(24) + `","questions":[{"kind":"long","prompt":"Write","points":10}]}`
	essay := readJSON[assessmentOut](t, fire(t, s, asTutor(http.MethodPost, "/api/classwork", body)))
	fire(t, s, asTutor(http.MethodPost, "/api/classwork/"+essay.ID+"/publish", ""))

	at := startAs(t, s, essay.ID)
	answer(t, s, at.ID, essay.Questions[0].ID, `{"text":"draft"}`)
	fire(t, s, asStudent(http.MethodPost, "/api/attempts/"+at.ID+"/submit", ""))
	if rec := fire(t, s, asStudent(http.MethodPost, "/api/attempts/"+at.ID+"/unsubmit", "")); rec.Code != http.StatusNoContent {
		t.Errorf("unsubmitting an assignment: %d %s", rec.Code, rec.Body)
	}
	if rec := answer(t, s, at.ID, essay.Questions[0].ID, `{"text":"better"}`); rec.Code != http.StatusNoContent {
		t.Errorf("editing after unsubmit: %d", rec.Code)
	}

	test := addTest(t, s, "")
	tat := startAs(t, s, test.ID)
	fire(t, s, asStudent(http.MethodPost, "/api/attempts/"+tat.ID+"/submit", ""))
	if rec := fire(t, s, asStudent(http.MethodPost, "/api/attempts/"+tat.ID+"/unsubmit", "")); rec.Code != http.StatusConflict {
		t.Errorf("unsubmitting a test: %d", rec.Code)
	}
}

func TestALateAssignmentIsMarkedLate(t *testing.T) {
	s, work, _ := newClassworkServer(t)

	body := `{"kind":"assignment","title":"Essay","due_at":"` + due(1) + `","late_until":"` + due(48) + `","questions":[{"kind":"short","prompt":"Capital of France?","accepted":["Paris"],"points":1}]}`
	a := readJSON[assessmentOut](t, fire(t, s, asTutor(http.MethodPost, "/api/classwork", body)))
	fire(t, s, asTutor(http.MethodPost, "/api/classwork/"+a.ID+"/publish", ""))

	s.now = func() time.Time { return fixedNow.Add(5 * time.Hour) }
	at := startAs(t, s, a.ID)
	answer(t, s, at.ID, a.Questions[0].ID, `{"text":" paris. "}`)
	fire(t, s, asStudent(http.MethodPost, "/api/attempts/"+at.ID+"/submit", ""))

	got := work.attempts[at.ID]
	if !got.Late || got.Score == nil || *got.Score != 1 {
		t.Errorf("attempt = %+v, want late with the short answer accepted", got)
	}
}

func TestQuestionsLockOnceAStudentStarts(t *testing.T) {
	s, _, _ := newClassworkServer(t)
	a := addTest(t, s, "")
	startAs(t, s, a.ID)

	body := `{"kind":"test","title":"Chapter 4 test","due_at":"` + due(48) + `","questions":[{"kind":"long","prompt":"new","points":1}]}`
	if rec := fire(t, s, asTutor(http.MethodPut, "/api/classwork/"+a.ID, body)); rec.Code != http.StatusConflict {
		t.Errorf("changing questions: %d", rec.Code)
	}
	body = `{"kind":"test","title":"Chapter 4 test","due_at":"` + due(48) + `","minutes":30}`
	if rec := fire(t, s, asTutor(http.MethodPut, "/api/classwork/"+a.ID, body)); rec.Code != http.StatusOK {
		t.Errorf("moving the date: %d %s", rec.Code, rec.Body)
	}
}

func TestStudentsOnlyReachTheirOwnWork(t *testing.T) {
	s, work, _ := newClassworkServer(t)

	draft := readJSON[assessmentOut](t, fire(t, s, asTutor(http.MethodPost, "/api/classwork", `{"kind":"test","title":"secret","due_at":"`+due(5)+`","questions":`+twoQuestions+`}`)))
	if rec := fire(t, s, asStudent(http.MethodGet, "/api/classwork/"+draft.ID, "")); rec.Code != http.StatusNotFound {
		t.Errorf("a draft: %d", rec.Code)
	}

	a := addTest(t, s, "")
	at := startAs(t, s, a.ID)
	work.mu.Lock()
	theirs := work.attempts[at.ID]
	theirs.StudentID = "someone-else"
	work.attempts[at.ID] = theirs
	work.mu.Unlock()

	if rec := fire(t, s, asStudent(http.MethodGet, "/api/attempts/"+at.ID, "")); rec.Code != http.StatusNotFound {
		t.Errorf("someone else's attempt: %d", rec.Code)
	}
	if rec := fire(t, s, asTutor(http.MethodPost, "/api/classwork/"+a.ID+"/start", "")); rec.Code != http.StatusForbidden {
		t.Errorf("the tutor starting a test: %d", rec.Code)
	}
}

func TestDuplicatingMakesAFreshDraft(t *testing.T) {
	s, _, _ := newClassworkServer(t)
	a := addTest(t, s, "")

	rec := fire(t, s, asTutor(http.MethodPost, "/api/classwork/"+a.ID+"/duplicate", ""))
	cp := readJSON[assessmentOut](t, rec)
	if cp.State != store.Draft || cp.DueAt != nil || cp.Title != "Copy of Chapter 4 test" || len(cp.Questions) != 2 || cp.Questions[0].ID == a.Questions[0].ID {
		t.Errorf("copy = %+v", cp)
	}
}

func filePut(t *testing.T, s *Server, path, name, body string, tutor bool) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	part, _ := form.CreateFormFile("file", name)
	io.WriteString(part, body)
	form.Close()

	token := studentToken
	if tutor {
		token = helperToken
	}
	req := signedInAs(httptest.NewRequest(http.MethodPut, path, &buf), token)
	req.Header.Set("Content-Type", form.FormDataContentType())
	return fire(t, s, req)
}

func TestAnAnswerSheetIsUploadedAndOnlyThePeopleInvolvedCanOpenIt(t *testing.T) {
	s, _, _ := newClassworkServer(t)
	body := `{"kind":"assignment","title":"Worksheet","due_at":"` + due(24) + `","questions":[{"kind":"file","prompt":"Upload your working","points":10},{"kind":"long","prompt":"Notes","points":0}]}`
	a := readJSON[assessmentOut](t, fire(t, s, asTutor(http.MethodPost, "/api/classwork", body)))
	fire(t, s, asTutor(http.MethodPost, "/api/classwork/"+a.ID+"/publish", ""))
	at := startAs(t, s, a.ID)

	if rec := filePut(t, s, "/api/attempts/"+at.ID+"/answers/"+a.Questions[1].ID+"/file", "x.pdf", "x", false); rec.Code != http.StatusBadRequest {
		t.Errorf("a file on a text question: %d", rec.Code)
	}
	if rec := filePut(t, s, "/api/attempts/"+at.ID+"/answers/"+a.Questions[0].ID+"/file", "working.pdf", "%PDF my working", false); rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}

	rec := fire(t, s, asTutor(http.MethodGet, "/api/attempts/"+at.ID+"/answers/"+a.Questions[0].ID+"/file", ""))
	if rec.Code != http.StatusOK || rec.Body.String() != "%PDF my working" {
		t.Errorf("tutor download: %d %q", rec.Code, rec.Body)
	}
	if rec := fire(t, s, guarded(httptest.NewRequest(http.MethodGet, "/api/attempts/"+at.ID+"/answers/"+a.Questions[0].ID+"/file", nil))); rec.Code != http.StatusUnauthorized {
		t.Errorf("signed out: %d", rec.Code)
	}
}

func TestATestPaperStaysHiddenUntilTheStart(t *testing.T) {
	s, _, _ := newClassworkServer(t)
	body := `{"kind":"test","title":"Paper test","due_at":"` + due(24) + `","minutes":60,"questions":[{"kind":"file","prompt":"Upload your answers","points":50}]}`
	a := readJSON[assessmentOut](t, fire(t, s, asTutor(http.MethodPost, "/api/classwork", body)))

	if rec := filePut(t, s, "/api/classwork/"+a.ID+"/paper", "paper.docx", "x", true); rec.Code != http.StatusBadRequest {
		t.Errorf("a non-PDF paper: %d", rec.Code)
	}
	if rec := filePut(t, s, "/api/classwork/"+a.ID+"/paper", "paper.pdf", "%PDF questions", true); rec.Code != http.StatusOK {
		t.Fatalf("paper: %d %s", rec.Code, rec.Body)
	}
	fire(t, s, asTutor(http.MethodPost, "/api/classwork/"+a.ID+"/publish", ""))

	if rec := fire(t, s, asStudent(http.MethodGet, "/api/classwork/"+a.ID+"/paper", "")); rec.Code != http.StatusNotFound {
		t.Errorf("paper before starting: %d", rec.Code)
	}
	startAs(t, s, a.ID)
	rec := fire(t, s, asStudent(http.MethodGet, "/api/classwork/"+a.ID+"/paper", ""))
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Errorf("paper after starting: %d %v", rec.Code, rec.Header())
	}
}

func TestEachStudentGetsTheirOwnShuffle(t *testing.T) {
	s, work, _ := newClassworkServer(t)

	var qs []string
	for i := range 8 {
		qs = append(qs, `{"kind":"short","prompt":"Q`+string(rune('A'+i))+`","accepted":["x"],"points":1}`)
	}
	body := `{"kind":"test","title":"Shuffled","due_at":"` + due(24) + `","shuffle":true,"questions":[` + strings.Join(qs, ",") + `]}`
	a := readJSON[assessmentOut](t, fire(t, s, asTutor(http.MethodPost, "/api/classwork", body)))
	fire(t, s, asTutor(http.MethodPost, "/api/classwork/"+a.ID+"/publish", ""))
	startAs(t, s, a.ID)

	first := readJSON[assessmentOut](t, fire(t, s, asStudent(http.MethodGet, "/api/classwork/"+a.ID, "")))
	again := readJSON[assessmentOut](t, fire(t, s, asStudent(http.MethodGet, "/api/classwork/"+a.ID, "")))
	same, inOrder := true, true
	for i := range first.Questions {
		same = same && first.Questions[i].ID == again.Questions[i].ID
		inOrder = inOrder && first.Questions[i].ID == work.questions[a.ID][i].ID
	}
	if !same {
		t.Error("the order changed on reload")
	}
	if inOrder {
		t.Error("shuffle is on but the order is the tutor's")
	}
}

func TestClassworkGoesAwayWithItsModule(t *testing.T) {
	s, _, _ := newClassworkServer(t)
	fire(t, s, asTutor(http.MethodPut, "/api/workspace/modules/classwork", `{"on":false}`))

	if rec := fire(t, s, asStudent(http.MethodGet, "/api/classwork", "")); rec.Code != http.StatusNotFound {
		t.Errorf("classwork off: %d", rec.Code)
	}
}
