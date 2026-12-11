package pass

import (
	"strings"
	"testing"
)

func TestCodesLookRight(t *testing.T) {
	code := NewCode()

	if len(code) != 9 || code[4] != '-' {
		t.Fatalf("code %q, want XXXX-XXXX", code)
	}
	for _, r := range strings.ReplaceAll(code, "-", "") {
		if !strings.ContainsRune(codeLetters, r) {
			t.Errorf("code %q has %q, which is easy to misread", code, r)
		}
	}
}

func TestCodesDoNotRepeat(t *testing.T) {
	seen := map[string]bool{}
	for range 2000 {
		code := NewCode()
		if seen[code] {
			t.Fatalf("NewCode repeated %q within 2000 tries", code)
		}
		seen[code] = true
	}
}

func TestACodeMatchesHowEverItIsTyped(t *testing.T) {
	stored := CodeHash("K7QP-3MXD")

	for _, typed := range []string{"K7QP-3MXD", "k7qp3mxd", " k7qp 3mxd ", "K7QP—3MXD"} {
		if !CodeMatches(stored, typed) {
			t.Errorf("%q did not match", typed)
		}
	}

	if CodeMatches(stored, "K7QP-3MXE") {
		t.Error("a different code matched")
	}
}
