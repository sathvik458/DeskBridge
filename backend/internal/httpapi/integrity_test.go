package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/sathvik458/deskbridge/backend/internal/store"
)

const copied = "Refraction happens because light travels at different speeds in different materials, so when a ray crosses from air into glass it slows down and bends toward the normal."

func TestTheCopyCheckIsOptInAndFindsCopies(t *testing.T) {
	s, work, _ := newClassworkServer(t)
	a := addTest(t, s, "")

	if rec := fire(t, s, asTutor(http.MethodGet, "/api/classwork/"+a.ID+"/similar", "")); rec.Code != http.StatusNotFound {
		t.Fatalf("before switching it on: %d", rec.Code)
	}
	fire(t, s, asTutor(http.MethodPut, "/api/workspace/modules/integrity", `{"on":true}`))

	essay := a.Questions[1].ID
	now := fixedNow
	for _, who := range []store.User{{ID: "aarav", DisplayName: "Aarav"}, {ID: "mira", DisplayName: "Mira"}, {ID: "kabir", DisplayName: "Kabir"}} {
		text := copied
		if who.ID == "kabir" {
			text = "When light changes medium its speed changes, which is why a straw in a glass of water looks broken at the surface."
		}
		if who.ID == "mira" {
			text = strings.Replace(copied, "different materials", "other materials", 1)
		}
		id := "attempt-" + who.ID
		work.attempts[id] = store.Attempt{ID: id, AssessmentID: a.ID, StudentID: who.ID, StudentName: who.DisplayName, SubmittedAt: &now}
		work.answers[id] = map[string]store.Answer{essay: {AttemptID: id, QuestionID: essay, Text: &text}}
	}

	got := readJSON[[]similarOut](t, fire(t, s, asTutor(http.MethodGet, "/api/classwork/"+a.ID+"/similar", "")))
	if len(got) != 1 {
		t.Fatalf("pairs = %+v", got)
	}
	names := got[0].A.Name + "+" + got[0].B.Name
	if names != "Aarav+Mira" && names != "Mira+Aarav" || got[0].Question != 2 || got[0].Score < 0.8 {
		t.Errorf("pair = %+v", got[0])
	}

	if rec := fire(t, s, asStudent(http.MethodGet, "/api/classwork/"+a.ID+"/similar", "")); rec.Code != http.StatusForbidden {
		t.Errorf("a student running the check: %d", rec.Code)
	}
}
