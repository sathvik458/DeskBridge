// Package httpapi is the HTTP surface of the Deskbridge server.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/limit"
	"github.com/sathvik458/deskbridge/backend/internal/live"
	"github.com/sathvik458/deskbridge/backend/internal/store"
	"github.com/sathvik458/deskbridge/backend/internal/vault"
)

// Declared here, where they are used, so handlers can be tested with fakes.
type DeviceStore interface {
	RegisterDevice(ctx context.Context, device store.Device) (store.Device, error)
	Device(ctx context.Context, id string) (store.Device, error)
	Devices(ctx context.Context) ([]store.Device, error)
	RecordHeartbeat(ctx context.Context, id string) error
}

type SessionStore interface {
	StartSession(ctx context.Context, session store.Session) (store.Session, error)
	Session(ctx context.Context, id string) (store.Session, error)
	CurrentSession(ctx context.Context, userID string) (store.Session, error)
	Sessions(ctx context.Context, userID string, limit int) ([]store.Session, error)
	PauseSession(ctx context.Context, id string) (store.Session, error)
	ResumeSession(ctx context.Context, id string) (store.Session, error)
	EndSession(ctx context.Context, id string) (store.Session, error)
}

type GoalStore interface {
	CreateGoal(ctx context.Context, goal store.Goal) (store.Goal, error)
	Goal(ctx context.Context, id string) (store.Goal, error)
	GoalsOn(ctx context.Context, userID, date string) ([]store.Goal, error)
	UpdateGoal(ctx context.Context, goal store.Goal) (store.Goal, error)
	SetGoalDone(ctx context.Context, id string, done bool) (store.Goal, error)
	DeleteGoal(ctx context.Context, id string) error
}

type MessageStore interface {
	CreateMessage(ctx context.Context, message store.Message) (store.Message, error)
	Message(ctx context.Context, id string) (store.Message, error)
	ThreadWith(ctx context.Context, studentID string, limit int) ([]store.Message, error)
	UnreadFor(ctx context.Context, viewerID, studentID string) ([]store.Message, error)
	Threads(ctx context.Context, tutorID string) ([]store.Thread, error)
	MarkMessageRead(ctx context.Context, id, readerID string) (store.Message, error)
	MarkThreadRead(ctx context.Context, viewerID, studentID string) (int, error)
	Announce(ctx context.Context, all []store.Message) error
}

type FileStore interface {
	RecordUpload(ctx context.Context, file store.File) (store.File, error)
	File(ctx context.Context, id string) (store.File, error)
	Files(ctx context.Context, category string) ([]store.File, error)
	ForgetFile(ctx context.Context, id string) (store.File, error)
}

type FocusStore interface {
	StartFocus(ctx context.Context, run store.FocusRun) (store.FocusRun, error)
	FocusRun(ctx context.Context, id string) (store.FocusRun, error)
	CurrentFocus(ctx context.Context, userID string) (store.FocusRun, error)
	CloseFocus(ctx context.Context, id, outcome string) (store.FocusRun, error)
	FinishedFocusBetween(ctx context.Context, userID string, from, to time.Time) (int, error)
	LastFinishedFocus(ctx context.Context, userID string, from, to time.Time) (string, error)
}

type InsightStore interface {
	SessionsBetween(ctx context.Context, userID string, from, to time.Time) ([]store.Session, error)
	GoalsBetween(ctx context.Context, userID, from, to string) ([]store.Goal, error)
}

type UserStore interface {
	User(ctx context.Context, id string) (store.User, error)
	UserByUsername(ctx context.Context, username string) (store.User, error)
	OneStudent(ctx context.Context) (store.User, error)
	Users(ctx context.Context) ([]store.User, error)
	PassHash(ctx context.Context, id string) (string, error)
	ClaimPassword(ctx context.Context, id, hash string) (bool, error)
	SetPassHash(ctx context.Context, id, hash string) error
}

type LoginStore interface {
	StartLogin(ctx context.Context, l store.Login) (store.Login, error)
	WhoIs(ctx context.Context, token string) (store.User, store.Login, error)
	TouchLogin(ctx context.Context, token string, stale time.Duration) error
	EndLogin(ctx context.Context, token string) error
	EndAllLogins(ctx context.Context, userID string) (int, error)
	SweepLogins(ctx context.Context) (int, error)
}

type NoticeStore interface {
	Note(ctx context.Context, n store.Notice, within time.Duration) (store.Notice, error)
	Notices(ctx context.Context, userID string, limit int) ([]store.Notice, error)
	UnseenNotices(ctx context.Context, userID string) (int, error)
	MarkNoticesSeen(ctx context.Context, userID string) (int, error)
	MutedBy(ctx context.Context, kind string) (map[string]bool, error)
	Mutes(ctx context.Context, userID string) (map[string]bool, error)
	SetMute(ctx context.Context, userID, kind string, muted bool) error
}

type RosterStore interface {
	AddStudent(ctx context.Context, e store.Enrolment, codeHash string, codeExpires time.Time) (store.Enrolment, error)
	Enrolment(ctx context.Context, studentID string) (store.Enrolment, error)
	Roster(ctx context.Context, tutorID string, withArchived bool) ([]store.Enrolment, error)
	UpdateEnrolment(ctx context.Context, e store.Enrolment) (store.Enrolment, error)
	SetArchived(ctx context.Context, studentID string, archived bool) (store.Enrolment, error)
	SetSetupCode(ctx context.Context, studentID, codeHash string, expires time.Time) error
	UseSetupCode(ctx context.Context, username string, matches func(hash string) bool, passHash string) (store.User, error)
	UsernameTaken(ctx context.Context, username string) (bool, error)
}

type ClassStore interface {
	CreateClass(ctx context.Context, c store.Class) (store.Class, error)
	UpdateClass(ctx context.Context, c store.Class) (store.Class, error)
	ArchiveClass(ctx context.Context, id string) error
	Class(ctx context.Context, id string) (store.Class, error)
	Classes(ctx context.Context, tutorID string) ([]store.Class, error)
	ClassesFor(ctx context.Context, studentID string) ([]store.Class, error)
	PlanAhead(ctx context.Context, c store.Class, until time.Time) (int, error)
	Sitting(ctx context.Context, id, viewerID string) (store.Sitting, error)
	SittingsFor(ctx context.Context, tutorID string, from, to time.Time) ([]store.Sitting, error)
	SittingsOf(ctx context.Context, studentID string, from, to time.Time) ([]store.Sitting, error)
	SetCancelled(ctx context.Context, meetingID string, cancelled bool) error
	Register(ctx context.Context, meetingID string) ([]store.Seat, error)
	Attend(ctx context.Context, meetingID, studentID, how string) error
	Unattend(ctx context.Context, meetingID, studentID string) error
	Expects(ctx context.Context, meetingID, studentID string) (bool, error)
	Audience(ctx context.Context, meetingID string) ([]string, error)
}

type MaterialStore interface {
	AddMaterial(ctx context.Context, m store.Material) (store.Material, error)
	Material(ctx context.Context, id string) (store.Material, error)
	Library(ctx context.Context, viewerID, role string) ([]store.Shelved, error)
	MaterialsFor(ctx context.Context, meetingID string) ([]store.Material, error)
	AddPiece(ctx context.Context, id string, index int, size int64) error
	FinishRecording(ctx context.Context, id string) (store.Material, error)
	RemoveMaterial(ctx context.Context, id string) (store.Material, error)
}

type PaymentStore interface {
	AddPayment(ctx context.Context, p store.Payment) (store.Payment, error)
	Payment(ctx context.Context, id string) (store.Payment, error)
	RemovePayment(ctx context.Context, id string) error
	PaymentsForMonth(ctx context.Context, tutorID, month string) ([]store.Payment, error)
	PaymentsOf(ctx context.Context, studentID string) ([]store.Payment, error)
	Received(ctx context.Context, tutorID, fromMonth string) ([]store.MonthTotal, error)
}

type BoardStore interface {
	AddMark(ctx context.Context, mark store.Mark) (store.Mark, error)
	MarksSince(ctx context.Context, since int64, limit int) ([]store.Mark, error)
	MarkExists(ctx context.Context, id string) (bool, error)
	TrimBoard(ctx context.Context) (int, error)
}

type sessionMove func(ctx context.Context, id string) (store.Session, error)

type Server struct {
	log           *slog.Logger
	version       string
	startedAt     time.Time
	devices       DeviceStore
	sessions      SessionStore
	goals         GoalStore
	messages      MessageStore
	files         FileStore
	board         BoardStore
	users         UserStore
	logins        LoginStore
	insights      InsightStore
	focus         FocusStore
	notices       NoticeStore
	roster        RosterStore
	classes       ClassStore
	materials     MaterialStore
	payments      PaymentStore
	recording     sync.Mutex
	vault         *vault.Vault
	secureCookies bool
	byName        *limit.Limiter
	byHost        *limit.Limiter
	feed          *live.Feed
	allowedOrigin string
	now           func() time.Time
}

// Stores is every piece of storage the server reads and writes. Each field is an
// interface declared in this package, so a test fills in only what it touches.
type Stores struct {
	Devices   DeviceStore
	Sessions  SessionStore
	Goals     GoalStore
	Messages  MessageStore
	Files     FileStore
	Board     BoardStore
	Users     UserStore
	Logins    LoginStore
	Insights  InsightStore
	Focus     FocusStore
	Notices   NoticeStore
	Roster    RosterStore
	Classes   ClassStore
	Materials MaterialStore
	Payments  PaymentStore
}

type Settings struct {
	Version       string
	StartedAt     time.Time
	AllowedOrigin string
	SecureCookies bool
}

func NewServer(log *slog.Logger, set Settings, data Stores, shelf *vault.Vault, feed *live.Feed) *Server {
	return &Server{
		log:           log,
		version:       set.Version,
		startedAt:     set.StartedAt,
		devices:       data.Devices,
		sessions:      data.Sessions,
		goals:         data.Goals,
		messages:      data.Messages,
		files:         data.Files,
		board:         data.Board,
		users:         data.Users,
		logins:        data.Logins,
		insights:      data.Insights,
		focus:         data.Focus,
		notices:       data.Notices,
		roster:        data.Roster,
		classes:       data.Classes,
		materials:     data.Materials,
		payments:      data.Payments,
		vault:         shelf,
		secureCookies: set.SecureCookies,
		// A person fumbling their own password gets a few tries; a script working
		// through a wordlist against one account does not. The host limit is the
		// wider net for someone spraying many usernames from one place.
		byName:        limit.New(5, 30*time.Second),
		byHost:        limit.New(20, 10*time.Second),
		feed:          feed,
		allowedOrigin: set.AllowedOrigin,
		now:           func() time.Time { return time.Now().UTC() },
	}
}

// SweepLimiters lets the background worker drop refilled buckets without this
// package importing the worker, or the worker knowing what a bucket is.
func (s *Server) SweepLimiters() int {
	return s.byName.Sweep() + s.byHost.Sweep()
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /api/status", s.handleStatus)

	mux.HandleFunc("POST /api/auth/claim", s.handleClaim)
	mux.HandleFunc("POST /api/auth/signin", s.handleSignIn)
	mux.HandleFunc("POST /api/auth/signout", s.handleSignOut)
	mux.HandleFunc("POST /api/auth/join", s.handleJoin)

	gated := http.NewServeMux()

	// Order matters: the guard runs first so a forged request is rejected before it
	// costs a database lookup.
	mux.Handle("/api/", s.withGuard(s.withSignIn(gated)))

	gated.HandleFunc("GET /api/auth/me", s.handleMe)
	gated.HandleFunc("POST /api/auth/password", s.handleChangePassword)

	gated.HandleFunc("POST /api/devices/register", s.handleRegisterDevice)
	gated.HandleFunc("GET /api/students", s.tutorsOnly(s.handleRoster))
	gated.HandleFunc("POST /api/students", s.tutorsOnly(s.handleAddStudent))
	gated.HandleFunc("PATCH /api/students/{id}", s.tutorsOnly(s.handleEditStudent))
	gated.HandleFunc("POST /api/students/{id}/code", s.tutorsOnly(s.handleNewCode))

	gated.HandleFunc("GET /api/devices", s.handleListDevices)
	gated.HandleFunc("GET /api/devices/{id}", s.handleGetDevice)
	gated.HandleFunc("POST /api/devices/{id}/heartbeat", s.handleDeviceHeartbeat)

	gated.HandleFunc("POST /api/sessions", s.handleStartSession)
	gated.HandleFunc("GET /api/sessions", s.handleListSessions)
	gated.HandleFunc("GET /api/sessions/current", s.handleCurrentSession)
	gated.HandleFunc("POST /api/sessions/{id}/pause", s.handlePauseSession)
	gated.HandleFunc("POST /api/sessions/{id}/resume", s.handleResumeSession)
	gated.HandleFunc("POST /api/sessions/{id}/end", s.handleEndSession)

	gated.HandleFunc("GET /api/goals", s.handleListGoals)
	gated.HandleFunc("POST /api/goals", s.handleCreateGoal)
	gated.HandleFunc("PATCH /api/goals/{id}", s.handleUpdateGoal)
	gated.HandleFunc("POST /api/goals/{id}/complete", s.handleCompleteGoal)
	gated.HandleFunc("POST /api/goals/{id}/reopen", s.handleReopenGoal)
	gated.HandleFunc("DELETE /api/goals/{id}", s.handleDeleteGoal)

	gated.HandleFunc("GET /api/messages", s.handleListMessages)
	gated.HandleFunc("GET /api/messages/unread", s.handleUnreadMessages)
	gated.HandleFunc("POST /api/messages", s.handleCreateMessage)
	gated.HandleFunc("POST /api/messages/read", s.handleMarkAllRead)
	gated.HandleFunc("POST /api/messages/{id}/read", s.handleMarkMessageRead)
	gated.HandleFunc("GET /api/classes", s.handleClasses)
	gated.HandleFunc("POST /api/classes", s.tutorsOnly(s.handleAddClass))
	gated.HandleFunc("PUT /api/classes/{id}", s.tutorsOnly(s.handleEditClass))
	gated.HandleFunc("DELETE /api/classes/{id}", s.tutorsOnly(s.handleEndClass))
	gated.HandleFunc("GET /api/meetings", s.handleMeetings)
	gated.HandleFunc("GET /api/meetings/{id}", s.handleMeeting)
	gated.HandleFunc("POST /api/meetings/{id}/join", s.handleJoinMeeting)
	gated.HandleFunc("POST /api/meetings/{id}/attendance", s.tutorsOnly(s.handleMark))
	gated.HandleFunc("POST /api/meetings/{id}/cancel", s.tutorsOnly(s.handleCancelMeeting))
	gated.HandleFunc("GET /api/library", s.handleLibrary)
	gated.HandleFunc("GET /api/meetings/{id}/materials", s.handleMeetingMaterials)
	gated.HandleFunc("POST /api/meetings/{id}/materials", s.tutorsOnly(s.handleUploadMaterial))
	gated.HandleFunc("POST /api/meetings/{id}/recordings", s.tutorsOnly(s.handleStartRecording))
	gated.HandleFunc("PUT /api/materials/{id}/pieces/{n}", s.tutorsOnly(s.handlePiece))
	gated.HandleFunc("POST /api/materials/{id}/finish", s.tutorsOnly(s.handleFinishRecording))
	gated.HandleFunc("GET /api/materials/{id}/view", s.handleView)
	gated.HandleFunc("DELETE /api/materials/{id}", s.tutorsOnly(s.handleDeleteMaterial))
	gated.HandleFunc("GET /api/payments", s.tutorsOnly(s.handleMonth))
	gated.HandleFunc("POST /api/payments", s.tutorsOnly(s.handleAddPayment))
	gated.HandleFunc("DELETE /api/payments/{id}", s.tutorsOnly(s.handleDeletePayment))
	gated.HandleFunc("GET /api/payments/received", s.tutorsOnly(s.handleReceived))
	gated.HandleFunc("GET /api/payments/mine", s.handleMyPayments)
	gated.HandleFunc("POST /api/messages/{id}/accept", s.tutorsOnly(s.handleAcceptTime))
	gated.HandleFunc("GET /api/threads", s.tutorsOnly(s.handleThreads))
	gated.HandleFunc("POST /api/announcements", s.tutorsOnly(s.handleAnnounce))

	gated.HandleFunc("GET /api/files", s.handleListFiles)
	gated.HandleFunc("POST /api/files", s.handleUploadFile)
	gated.HandleFunc("GET /api/files/{id}/download", s.handleDownloadFile)
	gated.HandleFunc("POST /api/files/{id}/verify", s.handleVerifyFile)
	gated.HandleFunc("DELETE /api/files/{id}", s.handleDeleteFile)

	gated.HandleFunc("GET /api/board/marks", s.handleBoardMarks)
	gated.HandleFunc("POST /api/board/marks", s.handleDrawStroke)
	gated.HandleFunc("DELETE /api/board/marks/{id}", s.handleEraseStroke)
	gated.HandleFunc("POST /api/board/clear", s.tutorsOnly(s.handleClearBoard))

	gated.HandleFunc("GET /api/insights", s.handleInsights)

	gated.HandleFunc("POST /api/focus", s.handleStartFocus)
	gated.HandleFunc("GET /api/focus/current", s.handleCurrentFocus)
	gated.HandleFunc("POST /api/focus/{id}/finish", s.handleFinishFocus)
	gated.HandleFunc("POST /api/focus/{id}/stop", s.handleStopFocus)

	gated.HandleFunc("GET /api/notices", s.handleListNotices)
	gated.HandleFunc("POST /api/notices/seen", s.handleMarkNoticesSeen)
	gated.HandleFunc("GET /api/notices/settings", s.handleNoticeSettings)
	gated.HandleFunc("PUT /api/notices/settings/{kind}", s.handleSetNoticeSwitch)

	gated.HandleFunc("GET /api/live", s.handleLiveStream)

	return s.withRequestLogging(s.withCORS(mux))
}
