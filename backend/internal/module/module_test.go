package module

import "testing"

func TestEverythingIsOnUntilSwitchedOff(t *testing.T) {
	on := Resolve(nil)
	for _, m := range Catalog() {
		if on[m.Key] != m.Default {
			t.Errorf("%s = %v, want its default %v", m.Key, on[m.Key], m.Default)
		}
	}
}

func TestAModuleGoesOffWithWhatItNeeds(t *testing.T) {
	on := Resolve(map[string]bool{Classes: false, Library: true})
	if on[Library] {
		t.Error("the library is on while classes are off")
	}
	if !on[Fees] {
		t.Error("fees went off with classes")
	}
}

func TestUnknownKeysAreIgnored(t *testing.T) {
	on := Resolve(map[string]bool{"payroll": true})
	if _, there := on["payroll"]; there {
		t.Error("an unknown module was switched on")
	}
	if _, ok := Find("payroll"); ok {
		t.Error("Find knows a module that is not in the catalog")
	}
}

func TestAnswerChecksAreOptIn(t *testing.T) {
	if Resolve(nil)[Integrity] {
		t.Error("answer checks are on before anyone chose them")
	}
	if Resolve(map[string]bool{Integrity: true, Classwork: false})[Integrity] {
		t.Error("answer checks are on without classwork")
	}
}
