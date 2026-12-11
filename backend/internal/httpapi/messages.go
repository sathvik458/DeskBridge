package httpapi

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/live"
	"github.com/sathvik458/deskbridge/backend/internal/store"
)

const (
	maxMessageBody = 4000
	// A student can ask for a slot up to two months out. Further than that is a
	// timetable conversation, not a one-off request.
	furthestAsk = 60 * 24 * time.Hour
)

type newMessage struct {
	StudentID  string     `json:"student_id"`
	Kind       string     `json:"kind"`
	Body       string     `json:"body"`
	SessionID  *string    `json:"session_id"`
	ProposedAt *time.Time `json:"proposed_at"`
}

// check is per role on purpose. A student can ask for help or for a time; the tutor
// answers in plain messages and reaches everyone through announcements.
func (m *newMessage) check(role string, now time.Time) error {
	if m.Kind == "" {
		m.Kind = store.MessageKindPlain
	}
	m.Body = strings.TrimSpace(m.Body)

	allowed := []string{store.MessageKindPlain}
	if role == store.RoleStudent {
		allowed = append(allowed, store.MessageKindHelp, store.MessageKindTiming)
	}
	if !slices.Contains(allowed, m.Kind) {
		return errors.New("you can't send that kind of message")
	}

	if m.Kind == store.MessageKindTiming {
		if m.ProposedAt == nil {
			return errors.New("pick a time to ask for")
		}
		if m.ProposedAt.Before(now) || m.ProposedAt.After(now.Add(furthestAsk)) {
			return errors.New("ask for a time in the next two months")
		}
		if m.Body == "" {
			m.Body = "Could we have a class then?"
		}
	} else {
		m.ProposedAt = nil
	}

	if m.Body == "" {
		return errors.New("body is required")
	}
	if len(m.Body) > maxMessageBody {
		return errors.New("body is too long")
	}

	return nil
}

type messageOut struct {
	ID         string  `json:"id"`
	StudentID  string  `json:"student_id"`
	From       string  `json:"from"`
	SenderID   string  `json:"sender_id"`
	Kind       string  `json:"kind"`
	Body       string  `json:"body"`
	SessionID  *string `json:"session_id"`
	ProposedAt *string `json:"proposed_at"`
	Read       bool    `json:"read"`
	CreatedAt  string  `json:"created_at"`
}

func dressMessage(m store.Message) messageOut {
	from := store.RoleTutor
	if m.FromStudent() {
		from = store.RoleStudent
	}

	out := messageOut{
		ID:        m.ID,
		StudentID: m.StudentID,
		From:      from,
		SenderID:  m.SenderID,
		Kind:      m.Kind,
		Body:      m.Body,
		SessionID: m.SessionID,
		Read:      m.IsRead(),
		CreatedAt: m.CreatedAt.Format(time.RFC3339),
	}
	if m.ProposedAt != nil {
		at := m.ProposedAt.Format(time.RFC3339)
		out.ProposedAt = &at
	}

	return out
}

func dressMessages(list []store.Message) []messageOut {
	out := make([]messageOut, 0, len(list))
	for _, m := range list {
		out = append(out, dressMessage(m))
	}
	return out
}

func (s *Server) handleListMessages(w http.ResponseWriter, r *http.Request) {
	who, ok := s.whoseDesk(w, r)
	if !ok {
		return
	}

	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))

	list, err := s.messages.ThreadWith(r.Context(), who, limit)
	if err != nil {
		s.log.Error("listing messages", "student_id", who, "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not list messages")
		return
	}

	s.writeJSON(w, http.StatusOK, dressMessages(list))
}

// A student sees their own thread; the tutor sees every thread at once, because the
// help banner has to show up whichever student they happen to be looking at.
func (s *Server) handleUnreadMessages(w http.ResponseWriter, r *http.Request) {
	me := userOf(r)

	thread := ""
	if me.Role == store.RoleStudent {
		thread = me.ID
	}

	list, err := s.messages.UnreadFor(r.Context(), me.ID, thread)
	if err != nil {
		s.log.Error("listing unread messages", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not list unread messages")
		return
	}

	s.writeJSON(w, http.StatusOK, dressMessages(list))
}

type threadOut struct {
	StudentID string      `json:"student_id"`
	Name      string      `json:"name"`
	Unread    int         `json:"unread"`
	Last      *messageOut `json:"last"`
}

func (s *Server) handleThreads(w http.ResponseWriter, r *http.Request) {
	list, err := s.messages.Threads(r.Context(), userOf(r).ID)
	if err != nil {
		s.log.Error("listing threads", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not list conversations")
		return
	}

	out := make([]threadOut, 0, len(list))
	for _, t := range list {
		row := threadOut{StudentID: t.StudentID, Name: t.Name, Unread: t.Unread}
		if t.Last != nil {
			last := dressMessage(*t.Last)
			row.Last = &last
		}
		out = append(out, row)
	}

	s.writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateMessage(w http.ResponseWriter, r *http.Request) {
	var in newMessage
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	me := userOf(r)
	if err := in.check(me.Role, s.now()); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// A student only ever writes into their own thread, whatever the body says.
	thread := me.ID
	if me.Role == store.RoleTutor {
		if in.StudentID == "" {
			s.writeError(w, http.StatusBadRequest, "say which student this is for")
			return
		}
		if _, ok := s.ownStudent(w, r, in.StudentID); !ok {
			return
		}
		thread = in.StudentID
	}

	m, err := s.messages.CreateMessage(r.Context(), store.Message{
		ID:         newID(),
		StudentID:  thread,
		SenderID:   me.ID,
		SessionID:  in.SessionID,
		Kind:       in.Kind,
		Body:       in.Body,
		ProposedAt: in.ProposedAt,
	})
	if errors.Is(err, store.ErrNoSuchSession) {
		s.writeError(w, http.StatusBadRequest, "that session does not exist")
		return
	}
	if err != nil {
		s.log.Error("creating message", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not send the message")
		return
	}

	body := map[string]any{"message_id": m.ID, "student_id": thread, "from": me.Role, "body": m.Body}
	to := s.deskPeople(r, thread)

	switch m.Kind {
	case store.MessageKindHelp:
		s.log.Info("help requested", "message_id", m.ID, "session_id", m.SessionID)
		s.tell(r, live.HelpRaised, body, to)
	case store.MessageKindTiming:
		body["proposed_at"] = m.ProposedAt.Format(time.RFC3339)
		s.tell(r, live.TimingAsked, body, to)
	default:
		s.tell(r, live.MessageSent, body, to)
	}

	s.writeJSON(w, http.StatusCreated, dressMessage(m))
}

type announcementIn struct {
	Body     string   `json:"body"`
	Students []string `json:"students"`
}

// handleAnnounce drops one note into several threads. An empty list means everyone
// still on the roster, which is what "no class on Friday" usually wants.
func (s *Server) handleAnnounce(w http.ResponseWriter, r *http.Request) {
	var in announcementIn
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	in.Body = strings.TrimSpace(in.Body)
	if in.Body == "" || len(in.Body) > maxMessageBody {
		s.writeError(w, http.StatusBadRequest, "write something short enough to send")
		return
	}

	me := userOf(r)
	roster, err := s.roster.Roster(r.Context(), me.ID, false)
	if err != nil {
		s.log.Error("reading the roster", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not send the announcement")
		return
	}

	mine := map[string]bool{}
	for _, e := range roster {
		mine[e.Student.ID] = true
	}

	picked := in.Students
	if len(picked) == 0 {
		for _, e := range roster {
			picked = append(picked, e.Student.ID)
		}
	}

	var batch []store.Message
	slices.Sort(picked)
	picked = slices.Compact(picked)
	for _, id := range picked {
		if !mine[id] {
			s.writeError(w, http.StatusBadRequest, "one of those students is not on your list")
			return
		}
		batch = append(batch, store.Message{ID: newID(), StudentID: id, SenderID: me.ID, Body: in.Body})
	}
	if len(batch) == 0 {
		s.writeError(w, http.StatusBadRequest, "add a student first")
		return
	}

	if err := s.messages.Announce(r.Context(), batch); err != nil {
		s.log.Error("announcing", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not send the announcement")
		return
	}

	s.announce(r, in.Body, picked)
	s.writeJSON(w, http.StatusCreated, map[string]int{"sent": len(batch)})
}

// announce is shared with the timetable, which posts its own changes the same way.
func (s *Server) announce(r *http.Request, body string, students []string) {
	s.tell(r, live.MessageSent, map[string]any{"from": store.RoleTutor, "kind": store.MessageKindAnnouncement, "body": body}, students)
}

func (s *Server) handleMarkMessageRead(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	me := userOf(r)

	m, err := s.messages.Message(r.Context(), id)
	if err == nil && !s.inThread(r, m.StudentID) {
		err = store.ErrNotFound
	}
	if errors.Is(err, store.ErrNotFound) {
		s.writeError(w, http.StatusNotFound, "message not found")
		return
	}
	if err != nil {
		s.log.Error("finding message", "message_id", id, "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not mark the message read")
		return
	}

	if m.SenderID == me.ID {
		s.writeError(w, http.StatusForbidden, "only the person it was sent to can mark it read")
		return
	}

	m, err = s.messages.MarkMessageRead(r.Context(), id, me.ID)
	if err != nil {
		s.log.Error("marking message read", "message_id", id, "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not mark the message read")
		return
	}

	s.writeJSON(w, http.StatusOK, dressMessage(m))
}

func (s *Server) handleMarkAllRead(w http.ResponseWriter, r *http.Request) {
	who, ok := s.whoseDesk(w, r)
	if !ok {
		return
	}

	marked, err := s.messages.MarkThreadRead(r.Context(), userOf(r).ID, who)
	if err != nil {
		s.log.Error("marking messages read", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not mark messages read")
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]int{"marked": marked})
}

// inThread is whether the signed-in person is one of the two people in a thread.
func (s *Server) inThread(r *http.Request, studentID string) bool {
	me := userOf(r)
	if me.Role == store.RoleStudent {
		return me.ID == studentID
	}

	e, err := s.roster.Enrolment(r.Context(), studentID)
	return err == nil && e.TutorID == me.ID
}
