package main

import (
	"testing"
	"time"
)

func TestPercentilesUseNearestRank(t *testing.T) {
	var d []time.Duration
	for i := 1; i <= 100; i++ {
		d = append(d, time.Duration(i)*time.Millisecond)
	}
	for p, want := range map[int]string{50: "50.0ms", 95: "95.0ms", 99: "99.0ms"} {
		if got := pct(d, p); got != want {
			t.Errorf("p%d = %s, want %s", p, got, want)
		}
	}
	if got := pct(d[:1], 99); got != "1.0ms" {
		t.Errorf("one sample: %s", got)
	}
}

func TestIDsFoldIntoOneRoute(t *testing.T) {
	got := shape("/api/attempts/0123456789abcdef01234567/answers/fedcba9876543210fedcba98?x=1")
	if got != "/api/attempts/{id}/answers/{id}" {
		t.Errorf("shape = %s", got)
	}
}
