package httpapi

import (
	"net/http"

	"github.com/sathvik458/deskbridge/backend/internal/similar"
)

type personOut struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type similarOut struct {
	QuestionID string    `json:"question_id"`
	Question   int       `json:"question"`
	A          personOut `json:"a"`
	B          personOut `json:"b"`
	Score      float64   `json:"score"`
	Jaccard    float64   `json:"jaccard"`
	Shared     string    `json:"shared"`
}

// handleSimilar checks written answers question by question. It flags and the tutor
// decides: two students who revised together can write alike.
func (s *Server) handleSimilar(w http.ResponseWriter, r *http.Request) {
	a, ok := s.ownAssessment(w, r)
	if !ok {
		return
	}

	qs, err := s.classwork.Questions(r.Context(), a.ID)
	if err != nil {
		s.log.Error("reading questions to compare", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not run the check")
		return
	}
	answers, err := s.classwork.WrittenAnswers(r.Context(), a.ID)
	if err != nil {
		s.log.Error("reading answers to compare", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not run the check")
		return
	}

	names := map[string]string{}
	byQuestion := map[string][]similar.Doc{}
	for _, ans := range answers {
		names[ans.StudentID] = ans.StudentName
		byQuestion[ans.QuestionID] = append(byQuestion[ans.QuestionID], similar.Doc{ID: ans.StudentID, Text: ans.Text})
	}

	out := []similarOut{}
	for i, q := range qs {
		if q.Kind != "long" && q.Kind != "short" {
			continue
		}
		for _, p := range similar.Find(byQuestion[q.ID], []string{q.Prompt, a.Instructions}, similar.Defaults) {
			out = append(out, similarOut{
				QuestionID: q.ID, Question: i + 1,
				A: personOut{p.A, names[p.A]}, B: personOut{p.B, names[p.B]},
				Score: round2(p.Score), Jaccard: round2(p.Jaccard), Shared: p.Shared,
			})
		}
	}

	s.writeJSON(w, http.StatusOK, out)
}

func round2(f float64) float64 {
	return float64(int(f*100+0.5)) / 100
}
