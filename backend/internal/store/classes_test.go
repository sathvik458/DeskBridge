package store

import (
	"context"
	"testing"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/timetable"
)

// testClock is Sunday 16 August 2026, 10:00 UTC.
func addTestClass(t *testing.T, s *Store, id string, everyone bool, students ...string) Class {
	t.Helper()

	weekdays, _ := timetable.DaysOf(time.Monday, time.Wednesday)
	c, err := s.CreateClass(context.Background(), Class{
		ID: id, TutorID: supporterID, Title: "Maths", Days: weekdays, Clock: "16:00", Minutes: 90,
		Zone: "UTC", FirstDay: "2026-08-01", Everyone: everyone, Students: students,
	})
	if err != nil {
		t.Fatalf("CreateClass() returned: %v", err)
	}
	return c
}

func TestPlanningTwiceAddsNothingNew(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	c := addTestClass(t, s, "c1", true)

	added, err := s.PlanAhead(ctx, c, testClock.Add(14*24*time.Hour))
	if err != nil {
		t.Fatalf("PlanAhead() returned: %v", err)
	}
	if added != 4 {
		t.Errorf("added %d, want two weeks of Mondays and Wednesdays", added)
	}

	again, _ := s.PlanAhead(ctx, c, testClock.Add(14*24*time.Hour))
	if again != 0 {
		t.Errorf("second pass added %d, want 0", again)
	}
}

func TestACancelledDayStaysCancelledWhenTheTimeMoves(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	c := addTestClass(t, s, "c1", true)
	s.PlanAhead(ctx, c, testClock.Add(7*24*time.Hour))

	monday := meetingID("c1", time.Date(2026, 8, 17, 16, 0, 0, 0, time.UTC))
	if err := s.SetCancelled(ctx, monday, true); err != nil {
		t.Fatalf("SetCancelled() returned: %v", err)
	}

	c.Clock = "17:00"
	moved, err := s.UpdateClass(ctx, c)
	if err != nil {
		t.Fatalf("UpdateClass() returned: %v", err)
	}
	s.PlanAhead(ctx, moved, testClock.Add(7*24*time.Hour))

	week, err := s.SittingsFor(ctx, supporterID, testClock, testClock.Add(7*24*time.Hour))
	if err != nil {
		t.Fatalf("SittingsFor() returned: %v", err)
	}
	for _, m := range week {
		if m.StartsAt.Day() == 17 && m.CancelledAt == nil {
			t.Errorf("Monday came back at %s", m.StartsAt)
		}
	}
	if len(week) != 2 {
		t.Errorf("week = %d meetings, want the cancelled Monday and Wednesday at 17:00", len(week))
	}
}

func TestEachReminderIsClaimedOnce(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	c := addTestClass(t, s, "c1", true)
	s.PlanAhead(ctx, c, testClock.Add(7*24*time.Hour))

	start := time.Date(2026, 8, 17, 16, 0, 0, 0, time.UTC)
	due, err := s.DueForWarning(ctx, start.Add(-4*time.Minute), 5*time.Minute)
	if err != nil || len(due) != 1 {
		t.Fatalf("DueForWarning() = %d, %v; want one", len(due), err)
	}

	first, _ := s.Claim(ctx, due[0].ID, "warned")
	second, _ := s.Claim(ctx, due[0].ID, "warned")
	if !first || second {
		t.Errorf("claims = %v then %v, want true then false", first, second)
	}

	if again, _ := s.DueForWarning(ctx, start.Add(-3*time.Minute), 5*time.Minute); len(again) != 0 {
		t.Error("a warned meeting was still due")
	}

	open, _ := s.DueForOpening(ctx, start.Add(time.Minute))
	if len(open) != 1 {
		t.Errorf("DueForOpening() = %d, want 1", len(open))
	}
}

func TestTheRegisterListsEveryoneExpected(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	other := addSecondStudent(t, s)
	c := addTestClass(t, s, "c1", true)
	s.PlanAhead(ctx, c, testClock.Add(7*24*time.Hour))
	id := meetingID("c1", time.Date(2026, 8, 17, 16, 0, 0, 0, time.UTC))

	if err := s.Attend(ctx, id, testUserID, AttendedJoined); err != nil {
		t.Fatalf("Attend() returned: %v", err)
	}
	s.Attend(ctx, id, testUserID, AttendedMarked)

	seats, err := s.Register(ctx, id)
	if err != nil {
		t.Fatalf("Register() returned: %v", err)
	}
	if len(seats) != 2 {
		t.Fatalf("register = %+v, want both students", seats)
	}
	for _, seat := range seats {
		if seat.StudentID == testUserID && (!seat.Present || *seat.How != AttendedJoined) {
			t.Errorf("present student = %+v, want the first record kept", seat)
		}
		if seat.StudentID == other && seat.Present {
			t.Error("the absent student is ticked")
		}
	}

	m, _ := s.Sitting(ctx, id, testUserID)
	if m.Present != 1 || m.Expected != 2 || !m.Attended {
		t.Errorf("sitting = %+v, want 1 of 2, attended", m)
	}
}

func TestAPickedClassIsOnlyForThosePicked(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	other := addSecondStudent(t, s)
	c := addTestClass(t, s, "c1", false, other)
	s.PlanAhead(ctx, c, testClock.Add(7*24*time.Hour))
	id := meetingID("c1", time.Date(2026, 8, 17, 16, 0, 0, 0, time.UTC))

	if in, _ := s.Expects(ctx, id, testUserID); in {
		t.Error("the student who was not picked is expected")
	}
	if in, _ := s.Expects(ctx, id, other); !in {
		t.Error("the picked student is not expected")
	}

	mine, _ := s.ClassesFor(ctx, testUserID)
	if len(mine) != 0 {
		t.Errorf("ClassesFor() = %+v, want none", mine)
	}
}
