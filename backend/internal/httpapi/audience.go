package httpapi

import (
	"net/http"

	"github.com/sathvik458/deskbridge/backend/internal/store"
)

// deskPeople is who hears about one student's desk: that student and their tutor,
// and nobody else on the server.
func (s *Server) deskPeople(r *http.Request, studentID string) []string {
	me := userOf(r)
	if me.Role == store.RoleTutor {
		return []string{me.ID, studentID}
	}

	e, err := s.roster.Enrolment(r.Context(), studentID)
	if err != nil {
		s.log.Error("finding a student's tutor", "student_id", studentID, "error", err)
		return []string{studentID}
	}

	return []string{studentID, e.TutorID}
}

// mayTouch is the ownership check for anything that belongs to one student. The
// student can change their own; the tutor can change anyone's.
func (s *Server) mayTouch(r *http.Request, ownerID string) bool {
	me := userOf(r)
	return me.ID == ownerID || me.Role == store.RoleTutor
}

func (s *Server) tutorOnlyAudience(r *http.Request) []string {
	return []string{userOf(r).ID}
}
