// Package module lists the parts of Deskbridge a workspace can switch on or off,
// the way an ERP lets a school turn off the stock module it will never use.
package module

import "slices"

const (
	Classes   = "classes"
	Library   = "library"
	Classwork = "classwork"
	Fees      = "fees"
	Board     = "whiteboard"
	Files     = "files"
	Study     = "study"
	Integrity = "integrity"
)

type Module struct {
	Key     string
	Name    string
	About   string
	Default bool
	// Needs names modules this one cannot work without.
	Needs []string
}

var catalog = []Module{
	{Key: Classes, Name: "Classes", About: "Timetable, reminders, join links and attendance", Default: true},
	{Key: Library, Name: "Library", About: "Class recordings and notes", Default: true, Needs: []string{Classes}},
	{Key: Classwork, Name: "Classwork", About: "Assignments and timed tests, with marking", Default: true},
	{Key: Fees, Name: "Fees", About: "Monthly fees and a hand-kept payment ledger", Default: true},
	{Key: Board, Name: "Whiteboard", About: "A shared board for working through a problem", Default: true},
	{Key: Files, Name: "Files", About: "Worksheets, photos of homework, anything to share", Default: true},
	{Key: Study, Name: "Study desk", About: "Study sessions, goals, focus timer and insights", Default: true},
	{Key: Integrity, Name: "Answer checks", About: "Flags written answers that look copied from each other", Default: false, Needs: []string{Classwork}},
}

func Catalog() []Module {
	return slices.Clone(catalog)
}

func Find(key string) (Module, bool) {
	i := slices.IndexFunc(catalog, func(m Module) bool { return m.Key == key })
	if i < 0 {
		return Module{}, false
	}
	return catalog[i], true
}

// Resolve applies saved switches over the defaults, then turns off anything whose
// dependency is off, so the library cannot be on while classes are not.
func Resolve(saved map[string]bool) map[string]bool {
	on := map[string]bool{}
	for _, m := range catalog {
		on[m.Key] = m.Default
		if v, ok := saved[m.Key]; ok {
			on[m.Key] = v
		}
	}
	for _, m := range catalog {
		for _, need := range m.Needs {
			if !on[need] {
				on[m.Key] = false
			}
		}
	}
	return on
}
