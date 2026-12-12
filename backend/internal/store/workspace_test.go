package store

import (
	"context"
	"testing"
)

func TestModuleSwitchesOverwrite(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	if err := s.SetModule(ctx, "fees", false); err != nil {
		t.Fatal(err)
	}
	if err := s.SetModule(ctx, "fees", true); err != nil {
		t.Fatal(err)
	}

	got, err := s.ModuleSwitches(ctx)
	if err != nil || len(got) != 1 || !got["fees"] {
		t.Errorf("switches = %v, %v", got, err)
	}
}

func TestSettingsSaveTogether(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	if err := s.SaveSettings(ctx, map[string]string{"name": "Bright Minds", "teacher": "Coach"}); err != nil {
		t.Fatal(err)
	}
	s.SaveSettings(ctx, map[string]string{"teacher": "Trainer"})

	got, _ := s.Settings(ctx)
	if got["name"] != "Bright Minds" || got["teacher"] != "Trainer" {
		t.Errorf("settings = %v", got)
	}
}
