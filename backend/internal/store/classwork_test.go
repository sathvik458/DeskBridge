package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func addTestAssessment(t *testing.T, s *Store, kind string) Assessment {
	t.Helper()

	due := testClock.Add(48 * time.Hour)
	a, err := s.CreateAssessment(context.Background(), Assessment{
		ID: "a1", TutorID: supporterID, Kind: kind, Title: "Chapter 4", DueAt: &due,
		Everyone: true, Results: "on_submit", Minutes: 30,
	}, []Question{
		{ID: "q1", Kind: "choice", Prompt: "2+2?", Choices: []string{"3", "4"}, Picks: []int{1}, Points: 2},
		{ID: "q2", Kind: "long", Prompt: "Explain", Points: 5},
	})
	if err != nil {
		t.Fatalf("CreateAssessment() returned: %v", err)
	}
	if _, err := s.Publish(context.Background(), a.ID); err != nil {
		t.Fatalf("Publish() returned: %v", err)
	}
	return a
}

func start(t *testing.T, s *Store) Attempt {
	t.Helper()
	deadline := testClock.Add(30 * time.Minute)
	at, err := s.StartAttempt(context.Background(), Attempt{ID: "t1", AssessmentID: "a1", StudentID: testUserID, StartedAt: testClock, DeadlineAt: &deadline})
	if err != nil {
		t.Fatalf("StartAttempt() returned: %v", err)
	}
	return at
}

func TestQuestionsKeepTheirKeysAndOrder(t *testing.T) {
	s := newTestStore(t)
	addTestAssessment(t, s, KindTest)

	qs, err := s.Questions(context.Background(), "a1")
	if err != nil || len(qs) != 2 {
		t.Fatalf("Questions() = %d, %v", len(qs), err)
	}
	if qs[0].ID != "q1" || len(qs[0].Picks) != 1 || qs[0].Picks[0] != 1 || qs[1].Kind != "long" {
		t.Errorf("questions = %+v", qs)
	}
}

func TestStartingTwiceKeepsTheFirstClock(t *testing.T) {
	s := newTestStore(t)
	addTestAssessment(t, s, KindTest)
	first := start(t, s)

	later := testClock.Add(10 * time.Minute)
	again, err := s.StartAttempt(context.Background(), Attempt{ID: "t2", AssessmentID: "a1", StudentID: testUserID, StartedAt: later, DeadlineAt: &later})
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != first.ID || !again.StartedAt.Equal(testClock) {
		t.Errorf("second start = %+v, want the first attempt back", again)
	}
}

func TestQuestionsLockOnceSomeoneStarts(t *testing.T) {
	s := newTestStore(t)
	a := addTestAssessment(t, s, KindTest)
	start(t, s)

	if _, err := s.UpdateAssessment(context.Background(), a, []Question{{ID: "q9", Kind: "short", Prompt: "new", Points: 1}}); !errors.Is(err, ErrLocked) {
		t.Errorf("error = %v, want ErrLocked", err)
	}
	// Moving the date is still fine.
	later := testClock.Add(72 * time.Hour)
	a.DueAt = &later
	if _, err := s.UpdateAssessment(context.Background(), a, nil); err != nil {
		t.Errorf("moving the due date: %v", err)
	}
}

func TestHandInMarksWhatItCanAndWaitsForTheRest(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	addTestAssessment(t, s, KindTest)
	at := start(t, s)

	essay := "because"
	if err := s.SaveAnswer(ctx, Answer{AttemptID: at.ID, QuestionID: "q1", Picked: []int{1}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAnswer(ctx, Answer{AttemptID: at.ID, QuestionID: "q2", Text: &essay}); err != nil {
		t.Fatal(err)
	}

	two := 2
	done, err := s.Submit(ctx, at.ID, false, false, map[string]*int{"q1": &two, "q2": nil})
	if err != nil {
		t.Fatalf("Submit() returned: %v", err)
	}
	if done.Score != nil || done.GradedAt != nil {
		t.Errorf("attempt = %+v, want it waiting for the essay", done)
	}

	if err := s.SaveAnswer(ctx, Answer{AttemptID: at.ID, QuestionID: "q1", Picked: []int{0}}); !errors.Is(err, ErrHandedIn) {
		t.Errorf("answer after hand-in: %v", err)
	}
	if _, err := s.Grade(ctx, at.ID, nil, nil, true); !errors.Is(err, ErrUnmarked) {
		t.Errorf("finishing with the essay unmarked: %v", err)
	}

	graded, err := s.Grade(ctx, at.ID, map[string]Given{"q2": {Points: 4}}, &essay, true)
	if err != nil {
		t.Fatalf("Grade() returned: %v", err)
	}
	if graded.Score == nil || *graded.Score != 6 || graded.GradedAt == nil {
		t.Errorf("graded = %+v, want 6", graded)
	}
}

func TestUnsubmitClearsTheMachineMarks(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	addTestAssessment(t, s, KindAssignment)
	at := start(t, s)

	zero := 0
	s.Submit(ctx, at.ID, false, false, map[string]*int{"q1": &zero, "q2": &zero})
	if err := s.Unsubmit(ctx, at.ID); err != nil {
		t.Fatalf("Unsubmit() returned: %v", err)
	}

	answers, _ := s.Answers(ctx, at.ID)
	if len(answers) != 0 {
		t.Errorf("answers = %+v, want the empty placeholders gone", answers)
	}

	two := 2
	s.Submit(ctx, at.ID, false, false, map[string]*int{"q1": &two, "q2": nil})
	if _, err := s.Grade(ctx, at.ID, map[string]Given{"q2": {Points: 3}}, nil, true); err != nil {
		t.Fatalf("Grade() returned: %v", err)
	}
	if err := s.Unsubmit(ctx, at.ID); !errors.Is(err, ErrHandedIn) {
		t.Errorf("unsubmit after the tutor marked it: %v", err)
	}
}

func TestLeavingIsCountedUntilHandIn(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	addTestAssessment(t, s, KindTest)
	at := start(t, s)

	s.LogEvent(ctx, at.ID, "left")
	s.LogEvent(ctx, at.ID, "back")
	n, err := s.LogEvent(ctx, at.ID, "fullscreen_off")
	if err != nil || n != 2 {
		t.Errorf("leaves = %d, %v; want 2", n, err)
	}

	s.Submit(ctx, at.ID, false, true, nil)
	if _, err := s.LogEvent(ctx, at.ID, "left"); !errors.Is(err, ErrHandedIn) {
		t.Errorf("event after hand-in: %v", err)
	}
	if events, _ := s.Events(ctx, at.ID); len(events) != 3 {
		t.Errorf("events = %d, want 3", len(events))
	}
}

func TestOverdueTestsAreFound(t *testing.T) {
	s := newTestStore(t)
	addTestAssessment(t, s, KindTest)
	start(t, s)

	if got, _ := s.OverdueTests(context.Background(), testClock.Add(30*time.Minute)); len(got) != 0 {
		t.Error("an attempt inside its grace period was called overdue")
	}
	if got, _ := s.OverdueTests(context.Background(), testClock.Add(32*time.Minute)); len(got) != 1 {
		t.Error("an attempt past its deadline was missed")
	}
}

func TestStudentsSeeOnlyWhatIsSetForThem(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	other := addSecondStudent(t, s)

	due := testClock.Add(time.Hour)
	_, err := s.CreateAssessment(ctx, Assessment{ID: "just-mira", TutorID: supporterID, Kind: KindAssignment, Title: "x",
		DueAt: &due, Results: "on_submit", Students: []string{other}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Publish(ctx, "just-mira")

	mine, _ := s.StudentClasswork(ctx, testUserID)
	theirs, _ := s.StudentClasswork(ctx, other)
	if len(mine) != 0 || len(theirs) != 1 {
		t.Errorf("mine = %d, theirs = %d", len(mine), len(theirs))
	}

	left, _ := s.StillToHandIn(ctx, "just-mira")
	if len(left) != 1 || left[0] != other {
		t.Errorf("still to hand in = %v", left)
	}
}

func TestHandedInFilesAreNotOrphans(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	addTestAssessment(t, s, KindAssignment)
	at := start(t, s)

	path, name := "fi/file1", "sheet.pdf"
	s.SaveAnswer(ctx, Answer{AttemptID: at.ID, QuestionID: "q2", FilePath: &path, FileName: &name, FileSize: 10})
	s.SetPaper(ctx, "a1", "pa/paper1", "paper.pdf")

	paths, _ := s.StoredPaths(ctx)
	if !paths["fi/file1"] || !paths["pa/paper1"] {
		t.Errorf("paths = %v, the sweeper would delete handed-in work", paths)
	}
}

func TestOnlyHandedInWritingIsChecked(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	addTestAssessment(t, s, KindAssignment)
	at := start(t, s)

	essay := "my answer"
	s.SaveAnswer(ctx, Answer{AttemptID: at.ID, QuestionID: "q2", Text: &essay})
	if got, _ := s.WrittenAnswers(ctx, "a1"); len(got) != 0 {
		t.Errorf("an unsubmitted answer was included: %+v", got)
	}

	s.Submit(ctx, at.ID, false, false, nil)
	got, err := s.WrittenAnswers(ctx, "a1")
	if err != nil || len(got) != 1 || got[0].Text != "my answer" || got[0].StudentName == "" {
		t.Errorf("written answers = %+v, %v", got, err)
	}
}
