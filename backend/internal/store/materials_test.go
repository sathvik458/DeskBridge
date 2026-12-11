package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func addTestRecording(t *testing.T, s *Store) Material {
	t.Helper()
	ctx := context.Background()

	c := addTestClass(t, s, "c1", true)
	s.PlanAhead(ctx, c, testClock.Add(7*24*time.Hour))

	m, err := s.AddMaterial(ctx, Material{
		ID: "r1", MeetingID: meetingID("c1", time.Date(2026, 8, 17, 16, 0, 0, 0, time.UTC)),
		Kind: MaterialRecording, Title: "Maths", StoredPath: "r1/r1", ContentType: "video/webm",
		State: StateWriting, CreatedBy: supporterID,
	})
	if err != nil {
		t.Fatalf("AddMaterial() returned: %v", err)
	}
	return m
}

func TestPiecesArriveInOrderOrNotAtAll(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	m := addTestRecording(t, s)

	if err := s.AddPiece(ctx, m.ID, 0, 100); err != nil {
		t.Fatalf("piece 0: %v", err)
	}
	if err := s.AddPiece(ctx, m.ID, 0, 100); !errors.Is(err, ErrOutOfStep) {
		t.Errorf("piece 0 again: %v, want ErrOutOfStep", err)
	}
	if err := s.AddPiece(ctx, m.ID, 2, 100); !errors.Is(err, ErrOutOfStep) {
		t.Errorf("piece 2 early: %v, want ErrOutOfStep", err)
	}

	got, _ := s.Material(ctx, m.ID)
	if got.Pieces != 1 || got.SizeBytes != 100 {
		t.Errorf("material = %+v, want one piece of 100 bytes", got)
	}
}

func TestOnlyFinishedMaterialsAreInTheLibrary(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	m := addTestRecording(t, s)

	if lib, _ := s.Library(ctx, testUserID, RoleStudent); len(lib) != 0 {
		t.Errorf("library = %+v while recording", lib)
	}

	s.AddPiece(ctx, m.ID, 0, 10)
	if _, err := s.FinishRecording(ctx, m.ID); err != nil {
		t.Fatalf("FinishRecording() returned: %v", err)
	}

	lib, err := s.Library(ctx, testUserID, RoleStudent)
	if err != nil {
		t.Fatalf("Library() returned: %v", err)
	}
	if len(lib) != 1 || lib[0].ClassTitle != "Maths" {
		t.Errorf("library = %+v", lib)
	}

	if err := s.AddPiece(ctx, m.ID, 1, 10); !errors.Is(err, ErrOutOfStep) {
		t.Error("a finished recording took another piece")
	}
}

func TestRecordingsAreNotOrphans(t *testing.T) {
	s := newTestStore(t)
	addTestRecording(t, s)

	paths, err := s.StoredPaths(context.Background())
	if err != nil {
		t.Fatalf("StoredPaths() returned: %v", err)
	}
	if !paths["r1/r1"] {
		t.Error("the sweeper would delete a recording it does not know about")
	}
}

func TestStaleRecordingsAreFound(t *testing.T) {
	s := newTestStore(t)
	addTestRecording(t, s)

	stale, err := s.StaleRecordings(context.Background(), testClock.Add(time.Minute))
	if err != nil || len(stale) != 1 {
		t.Errorf("StaleRecordings() = %d, %v; want 1", len(stale), err)
	}
}
