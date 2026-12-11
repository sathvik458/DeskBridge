package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/live"
	"github.com/sathvik458/deskbridge/backend/internal/store"
	"github.com/sathvik458/deskbridge/backend/internal/timetable"
)

// The join button opens ten minutes early, the way a waiting room does, and stays
// open until the class ends so a latecomer still gets in and still gets counted.
const joinEarly = 10 * time.Minute

// planNow is how far ahead a new or edited class is written out straight away, so
// it shows up on screen before the background worker's next pass.
const planNow = 14 * 24 * time.Hour

type classIn struct {
	Title    string   `json:"title"`
	Days     []int    `json:"days"`
	StartsAt string   `json:"starts_at"`
	Minutes  int      `json:"minutes"`
	Zone     string   `json:"zone"`
	FirstDay string   `json:"first_day"`
	LastDay  *string  `json:"last_day"`
	JoinLink *string  `json:"join_link"`
	Students []string `json:"students"`
}

type classOut struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Days     []int    `json:"days"`
	StartsAt string   `json:"starts_at"`
	Minutes  int      `json:"minutes"`
	Zone     string   `json:"zone"`
	FirstDay string   `json:"first_day"`
	LastDay  *string  `json:"last_day"`
	JoinLink *string  `json:"join_link,omitempty"`
	Everyone bool     `json:"everyone"`
	Students []string `json:"students"`
}

// Students don't get the link here. They get it from Join, which also marks them
// present, so bookmarking the Meet link can't skip attendance.
func dressClass(c store.Class, forTutor bool) classOut {
	out := classOut{
		ID: c.ID, Title: c.Title, StartsAt: c.Clock, Minutes: c.Minutes, Zone: c.Zone,
		FirstDay: c.FirstDay, LastDay: c.LastDay, Everyone: c.Everyone, Students: c.Students,
		Days: []int{},
	}
	for _, d := range c.Days.List() {
		out.Days = append(out.Days, int(d))
	}
	if out.Students == nil {
		out.Students = []string{}
	}
	if forTutor {
		out.JoinLink = c.JoinLink
	}
	return out
}

// toClass checks the form and turns it into a class. The plan is checked by the
// same code that will later expand it, so nothing saved here can fail to plan.
func (in classIn) toClass(id, tutorID string) (store.Class, error) {
	c := store.Class{
		ID: id, TutorID: tutorID, Title: strings.TrimSpace(in.Title), Clock: in.StartsAt,
		Minutes: in.Minutes, Zone: in.Zone, FirstDay: in.FirstDay, LastDay: trimmedOrNil(in.LastDay),
		Everyone: len(in.Students) == 0, Students: in.Students,
	}

	if c.Title == "" || len([]rune(c.Title)) > 80 {
		return c, errors.New("give the class a name of up to 80 characters")
	}

	week := make([]time.Weekday, 0, len(in.Days))
	for _, d := range in.Days {
		week = append(week, time.Weekday(d))
	}
	days, err := timetable.DaysOf(week...)
	if err != nil {
		return c, err
	}
	c.Days = days

	// A class with no repeating days is a one-off on its first day.
	if days == 0 {
		c.LastDay = &c.FirstDay
	}

	if link := trimmedOrNil(in.JoinLink); link != nil {
		u, err := url.Parse(*link)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return c, errors.New("the join link should be a full https:// address from Meet, Zoom or Teams")
		}
		c.JoinLink = link
	}

	p, err := c.Plan()
	if err != nil {
		return c, errors.New("that time zone is not one we know")
	}
	if err := p.Check(); err != nil {
		return c, err
	}

	return c, nil
}

func (s *Server) handleClasses(w http.ResponseWriter, r *http.Request) {
	me := userOf(r)

	var (
		list []store.Class
		err  error
	)
	if me.Role == store.RoleTutor {
		list, err = s.classes.Classes(r.Context(), me.ID)
	} else {
		list, err = s.classes.ClassesFor(r.Context(), me.ID)
	}
	if err != nil {
		s.log.Error("listing classes", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not read the timetable")
		return
	}

	out := make([]classOut, 0, len(list))
	for _, c := range list {
		out = append(out, dressClass(c, me.Role == store.RoleTutor))
	}
	s.writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAddClass(w http.ResponseWriter, r *http.Request) {
	var in classIn
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	c, err := in.toClass(newID(), userOf(r).ID)
	if err == nil {
		err = s.checkPicked(r, c.Students)
	}
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	saved, err := s.classes.CreateClass(r.Context(), c)
	if err != nil {
		s.log.Error("creating a class", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not save the class")
		return
	}

	s.planClass(r, saved)
	s.tellClass(r, saved, "New class: "+describe(saved))

	s.writeJSON(w, http.StatusCreated, dressClass(saved, true))
}

func (s *Server) handleEditClass(w http.ResponseWriter, r *http.Request) {
	old, ok := s.ownClass(w, r)
	if !ok {
		return
	}

	var in classIn
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	c, err := in.toClass(old.ID, old.TutorID)
	if err == nil {
		err = s.checkPicked(r, c.Students)
	}
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	saved, err := s.classes.UpdateClass(r.Context(), c)
	if err != nil {
		s.log.Error("updating a class", "class_id", c.ID, "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not save the class")
		return
	}

	s.planClass(r, saved)

	// Only say something when what a student would notice has changed.
	if describe(old) != describe(saved) || old.Title != saved.Title {
		s.tellClass(r, saved, "Timetable change: "+describe(saved))
	}

	s.writeJSON(w, http.StatusOK, dressClass(saved, true))
}

func (s *Server) handleEndClass(w http.ResponseWriter, r *http.Request) {
	c, ok := s.ownClass(w, r)
	if !ok {
		return
	}

	if err := s.classes.ArchiveClass(r.Context(), c.ID); err != nil {
		s.log.Error("archiving a class", "class_id", c.ID, "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not end the class")
		return
	}

	s.tellClass(r, c, c.Title+" has ended. Past notes and recordings stay in the library.")
	w.WriteHeader(http.StatusNoContent)
}

type sittingOut struct {
	ID        string  `json:"id"`
	ClassID   string  `json:"class_id"`
	Title     string  `json:"title"`
	StartsAt  string  `json:"starts_at"`
	EndsAt    string  `json:"ends_at"`
	State     string  `json:"state"`
	Present   *int    `json:"present,omitempty"`
	Expected  *int    `json:"expected,omitempty"`
	Attended  bool    `json:"attended"`
	JoinLink  *string `json:"join_link,omitempty"`
	CanJoin   bool    `json:"can_join"`
	Cancelled bool    `json:"cancelled"`
}

// stateOf is what the screen shows on the meeting's card.
func stateOf(m store.Sitting, now time.Time) string {
	switch {
	case m.CancelledAt != nil:
		return "cancelled"
	case !now.Before(m.EndsAt):
		return "over"
	case !now.Before(m.StartsAt):
		return "live"
	case m.StartsAt.Sub(now) <= joinEarly:
		return "soon"
	}
	return "upcoming"
}

func dressSitting(m store.Sitting, forTutor bool, now time.Time) sittingOut {
	out := sittingOut{
		ID: m.ID, ClassID: m.ClassID, Title: m.Title,
		StartsAt: m.StartsAt.Format(time.RFC3339), EndsAt: m.EndsAt.Format(time.RFC3339),
		State: stateOf(m, now), Attended: m.Attended, Cancelled: m.CancelledAt != nil,
	}
	out.CanJoin = out.State == "soon" || out.State == "live"

	if forTutor {
		present, expected := m.Present, m.Expected
		out.Present, out.Expected = &present, &expected
		out.JoinLink = m.JoinLink
	}
	return out
}

// handleMeetings is the diary: today by default, or any window up to six weeks.
func (s *Server) handleMeetings(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	from, to := now.Add(-12*time.Hour), now.Add(7*24*time.Hour)

	if v := r.URL.Query().Get("from"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, "from should be a time like 2026-09-07T00:00:00+05:30")
			return
		}
		from = t
	}
	if v := r.URL.Query().Get("to"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			s.writeError(w, http.StatusBadRequest, "to should be a time like 2026-09-08T00:00:00+05:30")
			return
		}
		to = t
	}
	if !to.After(from) || to.Sub(from) > 42*24*time.Hour {
		s.writeError(w, http.StatusBadRequest, "ask for a window of up to six weeks")
		return
	}

	me := userOf(r)
	var (
		list []store.Sitting
		err  error
	)
	if me.Role == store.RoleTutor {
		list, err = s.classes.SittingsFor(r.Context(), me.ID, from, to)
	} else {
		list, err = s.classes.SittingsOf(r.Context(), me.ID, from, to)
	}
	if err != nil {
		s.log.Error("listing meetings", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not read the timetable")
		return
	}

	out := make([]sittingOut, 0, len(list))
	for _, m := range list {
		out = append(out, dressSitting(m, me.Role == store.RoleTutor, now))
	}
	s.writeJSON(w, http.StatusOK, out)
}

type seatOut struct {
	StudentID string  `json:"student_id"`
	Name      string  `json:"name"`
	Present   bool    `json:"present"`
	How       *string `json:"how"`
	JoinedAt  *string `json:"joined_at"`
}

type meetingOut struct {
	sittingOut
	Register []seatOut `json:"register,omitempty"`
}

func (s *Server) handleMeeting(w http.ResponseWriter, r *http.Request) {
	m, ok := s.reachMeeting(w, r)
	if !ok {
		return
	}

	me := userOf(r)
	out := meetingOut{sittingOut: dressSitting(m, me.Role == store.RoleTutor, s.now())}

	if me.Role == store.RoleTutor {
		seats, err := s.classes.Register(r.Context(), m.ID)
		if err != nil {
			s.log.Error("reading the register", "meeting_id", m.ID, "error", err)
			s.writeError(w, http.StatusInternalServerError, "could not read who came")
			return
		}
		out.Register = make([]seatOut, 0, len(seats))
		for _, seat := range seats {
			row := seatOut{StudentID: seat.StudentID, Name: seat.Name, Present: seat.Present, How: seat.How}
			if seat.JoinedAt != nil {
				at := seat.JoinedAt.Format(time.RFC3339)
				row.JoinedAt = &at
			}
			out.Register = append(out.Register, row)
		}
	}

	s.writeJSON(w, http.StatusOK, out)
}

// handleJoin counts the student in and hands back where the class is happening.
// Pressing Join twice is fine; the first press is the time that is kept.
func (s *Server) handleJoinMeeting(w http.ResponseWriter, r *http.Request) {
	m, ok := s.reachMeeting(w, r)
	if !ok {
		return
	}

	me := userOf(r)
	now := s.now()

	if m.CancelledAt != nil {
		s.writeError(w, http.StatusConflict, "this class was cancelled")
		return
	}

	if me.Role == store.RoleStudent {
		if now.Before(m.StartsAt.Add(-joinEarly)) || !now.Before(m.EndsAt) {
			s.writeError(w, http.StatusConflict, "you can join from ten minutes before the start until the end")
			return
		}

		if err := s.classes.Attend(r.Context(), m.ID, me.ID, store.AttendedJoined); err != nil {
			s.log.Error("recording attendance", "meeting_id", m.ID, "error", err)
			s.writeError(w, http.StatusInternalServerError, "could not let you in")
			return
		}

		if !m.Attended {
			s.tell(r, live.Attended, map[string]any{"meeting_id": m.ID, "student_id": me.ID, "name": me.DisplayName},
				[]string{m.TutorID})
		}
	}

	s.writeJSON(w, http.StatusOK, map[string]any{"join_link": m.JoinLink})
}

type markIn struct {
	StudentID string `json:"student_id"`
	Present   bool   `json:"present"`
}

// handleMark is the tutor ticking the register by hand, for the student who joined
// by phone or whose browser never pressed the button.
func (s *Server) handleMark(w http.ResponseWriter, r *http.Request) {
	m, ok := s.reachMeeting(w, r)
	if !ok {
		return
	}

	var in markIn
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	expected, err := s.classes.Expects(r.Context(), m.ID, in.StudentID)
	if err == nil && (!expected || in.StudentID == m.TutorID) {
		s.writeError(w, http.StatusBadRequest, "that student is not in this class")
		return
	}
	if err == nil {
		if in.Present {
			err = s.classes.Attend(r.Context(), m.ID, in.StudentID, store.AttendedMarked)
		} else {
			err = s.classes.Unattend(r.Context(), m.ID, in.StudentID)
		}
	}
	if err != nil {
		s.log.Error("marking attendance", "meeting_id", m.ID, "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not update the register")
		return
	}

	s.tell(r, live.Attended, map[string]any{"meeting_id": m.ID, "student_id": in.StudentID}, s.tutorOnlyAudience(r))
	w.WriteHeader(http.StatusNoContent)
}

type cancelIn struct {
	Cancelled bool `json:"cancelled"`
}

func (s *Server) handleCancelMeeting(w http.ResponseWriter, r *http.Request) {
	m, ok := s.reachMeeting(w, r)
	if !ok {
		return
	}

	var in cancelIn
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.now().Before(m.EndsAt) {
		s.writeError(w, http.StatusConflict, "that class is already over")
		return
	}

	if err := s.classes.SetCancelled(r.Context(), m.ID, in.Cancelled); err != nil {
		s.log.Error("cancelling a meeting", "meeting_id", m.ID, "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not change the class")
		return
	}

	c, err := s.classes.Class(r.Context(), m.ClassID)
	if err == nil {
		line := m.Title + " is cancelled on " + whenLocal(m.StartsAt, c.Zone)
		if !in.Cancelled {
			line = m.Title + " is back on for " + whenLocal(m.StartsAt, c.Zone)
		}
		s.tellClass(r, c, line)
	}

	w.WriteHeader(http.StatusNoContent)
}

type acceptIn struct {
	Minutes  int     `json:"minutes"`
	Title    string  `json:"title"`
	Zone     string  `json:"zone"`
	JoinLink *string `json:"join_link"`
}

// handleAcceptTime books a student's requested slot as a one-off class, so it gets
// the same reminders, join button and register as any other.
func (s *Server) handleAcceptTime(w http.ResponseWriter, r *http.Request) {
	var in acceptIn
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	asked, err := s.messages.Message(r.Context(), r.PathValue("id"))
	if err == nil && (asked.Kind != store.MessageKindTiming || !s.inThread(r, asked.StudentID)) {
		err = store.ErrNotFound
	}
	if errors.Is(err, store.ErrNotFound) {
		s.writeError(w, http.StatusNotFound, "no such request")
		return
	}
	if err != nil {
		s.log.Error("finding a timing request", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not book that")
		return
	}
	if asked.ProposedAt.Before(s.now()) {
		s.writeError(w, http.StatusConflict, "that time has already gone")
		return
	}

	zone, err := time.LoadLocation(in.Zone)
	if err != nil || in.Zone == "" {
		s.writeError(w, http.StatusBadRequest, "that time zone is not one we know")
		return
	}
	if in.Minutes == 0 {
		in.Minutes = 60
	}
	if strings.TrimSpace(in.Title) == "" {
		in.Title = "Extra class"
	}

	at := asked.ProposedAt.In(zone)
	day := at.Format("2006-01-02")

	// Pressing Book it twice, or on two tabs, should not make two classes.
	if theirs, err := s.classes.ClassesFor(r.Context(), asked.StudentID); err == nil {
		for _, c := range theirs {
			if c.Days == 0 && !c.Everyone && c.FirstDay == day && c.Clock == at.Format("15:04") {
				s.writeError(w, http.StatusConflict, "that time is already booked")
				return
			}
		}
	}
	form := classIn{
		Title: in.Title, StartsAt: at.Format("15:04"), Minutes: in.Minutes, Zone: in.Zone,
		FirstDay: day, LastDay: &day, JoinLink: in.JoinLink, Students: []string{asked.StudentID},
	}

	c, err := form.toClass(newID(), userOf(r).ID)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	saved, err := s.classes.CreateClass(r.Context(), c)
	if err != nil {
		s.log.Error("booking an extra class", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not book that")
		return
	}

	s.planClass(r, saved)
	s.tellClass(r, saved, "Booked: "+saved.Title+" on "+whenLocal(*asked.ProposedAt, saved.Zone))

	s.writeJSON(w, http.StatusCreated, dressClass(saved, true))
}

func (s *Server) ownClass(w http.ResponseWriter, r *http.Request) (store.Class, bool) {
	c, err := s.classes.Class(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) || (err == nil && (c.TutorID != userOf(r).ID || c.ArchivedAt != nil)) {
		s.writeError(w, http.StatusNotFound, "no such class")
		return store.Class{}, false
	}
	if err != nil {
		s.log.Error("finding a class", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not find that class")
		return store.Class{}, false
	}
	return c, true
}

// reachMeeting finds a meeting the signed-in person belongs at. Anyone else gets a
// 404 rather than a 403, so meeting ids cannot be probed.
func (s *Server) reachMeeting(w http.ResponseWriter, r *http.Request) (store.Sitting, bool) {
	return s.reachMeetingID(w, r, r.PathValue("id"))
}

func (s *Server) reachMeetingID(w http.ResponseWriter, r *http.Request, id string) (store.Sitting, bool) {
	me := userOf(r)

	m, err := s.classes.Sitting(r.Context(), id, me.ID)
	if err == nil {
		if me.Role == store.RoleTutor {
			if m.TutorID != me.ID {
				err = store.ErrNotFound
			}
		} else {
			var in bool
			if in, err = s.classes.Expects(r.Context(), id, me.ID); err == nil && !in {
				err = store.ErrNotFound
			}
		}
	}

	if errors.Is(err, store.ErrNotFound) {
		s.writeError(w, http.StatusNotFound, "no such class")
		return store.Sitting{}, false
	}
	if err != nil {
		s.log.Error("finding a meeting", "meeting_id", id, "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not find that class")
		return store.Sitting{}, false
	}
	return m, true
}

func (s *Server) checkPicked(r *http.Request, students []string) error {
	for _, id := range students {
		e, err := s.roster.Enrolment(r.Context(), id)
		if err != nil || e.TutorID != userOf(r).ID {
			return errors.New("one of those students is not on your list")
		}
	}
	return nil
}

func (s *Server) planClass(r *http.Request, c store.Class) {
	if _, err := s.classes.PlanAhead(r.Context(), c, s.now().Add(planNow)); err != nil {
		s.log.Error("planning a class", "class_id", c.ID, "error", err)
	}
}

// tellClass drops a line into the thread of everyone in a class and rings them, so
// "the time moved" is in the conversation and not only in a toast that fades.
func (s *Server) tellClass(r *http.Request, c store.Class, line string) {
	me := userOf(r)

	students := c.Students
	if c.Everyone {
		roster, err := s.roster.Roster(r.Context(), me.ID, false)
		if err != nil {
			s.log.Error("reading the roster", "error", err)
			return
		}
		students = nil
		for _, e := range roster {
			students = append(students, e.Student.ID)
		}
	}
	if len(students) == 0 {
		return
	}

	batch := make([]store.Message, 0, len(students))
	for _, id := range students {
		batch = append(batch, store.Message{ID: newID(), StudentID: id, SenderID: me.ID, Body: line})
	}
	if err := s.messages.Announce(r.Context(), batch); err != nil {
		s.log.Error("posting a timetable change", "class_id", c.ID, "error", err)
	}

	s.tell(r, live.ClassChanged, map[string]any{"class_id": c.ID, "name": c.Title, "body": line},
		append(students, me.ID))
}

var dayNames = []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}

// describe is the one line a student reads: "Maths — Mon, Wed, Fri at 16:00 for 90 min".
func describe(c store.Class) string {
	when := "on " + c.FirstDay
	if c.Days != 0 {
		names := []string{}
		for _, d := range c.Days.List() {
			names = append(names, dayNames[d])
		}
		when = strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s — %s at %s for %d min", c.Title, when, c.Clock, c.Minutes)
}

func whenLocal(t time.Time, zone string) string {
	if z, err := time.LoadLocation(zone); err == nil {
		t = t.In(z)
	}
	return t.Format("Mon 2 Jan, 15:04")
}
