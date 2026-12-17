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
	"github.com/sathvik458/deskbridge/backend/internal/module"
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

type WorkspaceStore interface {
	ModuleSwitches(ctx context.Context) (map[string]bool, error)
	SetModule(ctx context.Context, key string, on bool) error
	Settings(ctx context.Context) (map[string]string, error)
	SaveSettings(ctx context.Context, values map[string]string) error
}

type ClassworkStore interface {
	CreateAssessment(ctx context.Context, a store.Assessment, qs []store.Question) (store.Assessment, error)
	UpdateAssessment(ctx context.Context, a store.Assessment, qs []store.Question) (store.Assessment, error)
	Publish(ctx context.Context, id string) (store.Assessment, error)
	ArchiveAssessment(ctx context.Context, id string) error
	ReleaseMarks(ctx context.Context, id string) error
	SetPaper(ctx context.Context, id, path, name string) (*string, error)
	Assessment(ctx context.Context, id string) (store.Assessment, error)
	Questions(ctx context.Context, assessmentID string) ([]store.Question, error)
	TutorClasswork(ctx context.Context, tutorID string) ([]store.Tally, error)
	StudentClasswork(ctx context.Context, studentID string) ([]store.Work, error)
	SetFor(ctx context.Context, assessmentID, studentID string) (bool, error)
	Takers(ctx context.Context, assessmentID string) ([]store.User, error)
	StartAttempt(ctx context.Context, a store.Attempt) (store.Attempt, error)
	AttemptFor(ctx context.Context, assessmentID, studentID string) (store.Attempt, error)
	AttemptByID(ctx context.Context, id string) (store.Attempt, error)
	Attempts(ctx context.Context, assessmentID string) ([]store.Attempt, error)
	SaveAnswer(ctx context.Context, a store.Answer) error
	ReplaceFile(ctx context.Context, a store.Answer) (*string, error)
	Answers(ctx context.Context, attemptID string) ([]store.Answer, error)
	Submit(ctx context.Context, attemptID string, late, auto bool, marks map[string]*int) (store.Attempt, error)
	Unsubmit(ctx context.Context, attemptID string) error
	Grade(ctx context.Context, attemptID string, marks map[string]store.Given, feedback *string, finish bool) (store.Attempt, error)
	Retake(ctx context.Context, attemptID string) error
	LogEvent(ctx context.Context, attemptID, kind string) (int, error)
	Events(ctx context.Context, attemptID string) ([]store.AttemptEvent, error)
	OverdueTests(ctx context.Context, now time.Time) ([]store.Attempt, error)
	DueWithin(ctx context.Context, now time.Time, within time.Duration, reminder string) ([]store.Assessment, error)
	ClaimReminder(ctx context.Context, assessmentID, reminder string) (bool, error)
	StillToHandIn(ctx context.Context, assessmentID string) ([]string, error)
	WrittenAnswers(ctx context.Context, assessmentID string) ([]store.WrittenAnswer, error)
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
	workspace     WorkspaceStore
	classwork     ClassworkStore
	switches      switches
	watch         *watch
	metricsToken  string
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
	Workspace WorkspaceStore
	Classwork ClassworkStore
}

type Settings struct {
	MetricsToken  string
	Version       string
	StartedAt     time.Time
	AllowedOrigin string
	SecureCookies bool
}

func NewServer(log *slog.Logger, set Settings, data Stores, shelf *vault.Vault, feed *live.Feed) *Server {
	s := &Server{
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
		workspace:     data.Workspace,
		classwork:     data.Classwork,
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
		metricsToken:  set.MetricsToken,
	}
	s.setUpWatch()
	return s
}

// SweepLimiters lets the background worker drop refilled buckets without this
// package importing the worker, or the worker knowing what a bucket is.
func (s *Server) SweepLimiters() int {
	return s.byName.Sweep() + s.byHost.Sweep()
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /metrics", s.handleMetrics)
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
	gated.HandleFunc("GET /api/live", s.handleLiveStream)

	// The core every workspace has: people, messages, notices and devices.
	gated.HandleFunc("GET /api/workspace", s.handleWorkspace)
	gated.HandleFunc("PUT /api/workspace", s.tutorsOnly(s.handleRename))
	gated.HandleFunc("PUT /api/workspace/modules/{key}", s.tutorsOnly(s.handleSwitchModule))

	gated.HandleFunc("GET /api/students", s.tutorsOnly(s.handleRoster))
	gated.HandleFunc("POST /api/students", s.tutorsOnly(s.handleAddStudent))
	gated.HandleFunc("PATCH /api/students/{id}", s.tutorsOnly(s.handleEditStudent))
	gated.HandleFunc("POST /api/students/{id}/code", s.tutorsOnly(s.handleNewCode))

	gated.HandleFunc("POST /api/devices/register", s.handleRegisterDevice)
	gated.HandleFunc("GET /api/devices", s.handleListDevices)
	gated.HandleFunc("GET /api/devices/{id}", s.handleGetDevice)
	gated.HandleFunc("POST /api/devices/{id}/heartbeat", s.handleDeviceHeartbeat)

	gated.HandleFunc("GET /api/messages", s.handleListMessages)
	gated.HandleFunc("GET /api/messages/unread", s.handleUnreadMessages)
	gated.HandleFunc("POST /api/messages", s.handleCreateMessage)
	gated.HandleFunc("POST /api/messages/read", s.handleMarkAllRead)
	gated.HandleFunc("POST /api/messages/{id}/read", s.handleMarkMessageRead)
	gated.HandleFunc("GET /api/threads", s.tutorsOnly(s.handleThreads))
	gated.HandleFunc("POST /api/announcements", s.tutorsOnly(s.handleAnnounce))

	gated.HandleFunc("GET /api/notices", s.handleListNotices)
	gated.HandleFunc("POST /api/notices/seen", s.handleMarkNoticesSeen)
	gated.HandleFunc("GET /api/notices/settings", s.handleNoticeSettings)
	gated.HandleFunc("PUT /api/notices/settings/{kind}", s.handleSetNoticeSwitch)

	// Everything else belongs to a module the tutor can switch off.
	classes := s.mount(gated, module.Classes)
	classes("GET /api/classes", s.handleClasses)
	classes("POST /api/classes", s.tutorsOnly(s.handleAddClass))
	classes("PUT /api/classes/{id}", s.tutorsOnly(s.handleEditClass))
	classes("DELETE /api/classes/{id}", s.tutorsOnly(s.handleEndClass))
	classes("GET /api/meetings", s.handleMeetings)
	classes("GET /api/meetings/{id}", s.handleMeeting)
	classes("POST /api/meetings/{id}/join", s.handleJoinMeeting)
	classes("POST /api/meetings/{id}/attendance", s.tutorsOnly(s.handleMark))
	classes("POST /api/meetings/{id}/cancel", s.tutorsOnly(s.handleCancelMeeting))
	classes("POST /api/messages/{id}/accept", s.tutorsOnly(s.handleAcceptTime))

	library := s.mount(gated, module.Library)
	library("GET /api/library", s.handleLibrary)
	library("GET /api/meetings/{id}/materials", s.handleMeetingMaterials)
	library("POST /api/meetings/{id}/materials", s.tutorsOnly(s.handleUploadMaterial))
	library("POST /api/meetings/{id}/recordings", s.tutorsOnly(s.handleStartRecording))
	library("PUT /api/materials/{id}/pieces/{n}", s.tutorsOnly(s.handlePiece))
	library("POST /api/materials/{id}/finish", s.tutorsOnly(s.handleFinishRecording))
	library("GET /api/materials/{id}/view", s.handleView)
	library("DELETE /api/materials/{id}", s.tutorsOnly(s.handleDeleteMaterial))

	work := s.mount(gated, module.Classwork)
	work("GET /api/classwork", s.handleClasswork)
	work("POST /api/classwork", s.tutorsOnly(s.handleAddAssessment))
	work("GET /api/classwork/{id}", s.handleAssessment)
	work("PUT /api/classwork/{id}", s.tutorsOnly(s.handleEditAssessment))
	work("DELETE /api/classwork/{id}", s.tutorsOnly(s.handleArchiveAssessment))
	work("POST /api/classwork/{id}/publish", s.tutorsOnly(s.handlePublish))
	work("POST /api/classwork/{id}/duplicate", s.tutorsOnly(s.handleDuplicate))
	work("POST /api/classwork/{id}/release", s.tutorsOnly(s.handleRelease))
	work("PUT /api/classwork/{id}/paper", s.tutorsOnly(s.handlePaper))
	work("GET /api/classwork/{id}/paper", s.handleViewPaper)
	work("GET /api/classwork/{id}/results", s.tutorsOnly(s.handleResults))
	work("POST /api/classwork/{id}/start", s.studentsOnly(s.handleStart))
	work("GET /api/attempts/{id}", s.handleAttempt)
	work("PUT /api/attempts/{id}/answers/{question}", s.studentsOnly(s.handleAnswer))
	work("PUT /api/attempts/{id}/answers/{question}/file", s.studentsOnly(s.handleHandInFile))
	work("GET /api/attempts/{id}/answers/{question}/file", s.handleAnswerFile)
	work("POST /api/attempts/{id}/events", s.studentsOnly(s.handleEvent))
	work("POST /api/attempts/{id}/submit", s.studentsOnly(s.handleSubmit))
	work("POST /api/attempts/{id}/unsubmit", s.studentsOnly(s.handleUnsubmit))
	work("POST /api/attempts/{id}/grade", s.tutorsOnly(s.handleGrade))
	work("POST /api/attempts/{id}/retake", s.tutorsOnly(s.handleRetake))

	checks := s.mount(gated, module.Integrity)
	checks("GET /api/classwork/{id}/similar", s.tutorsOnly(s.handleSimilar))

	fees := s.mount(gated, module.Fees)
	fees("GET /api/payments", s.tutorsOnly(s.handleMonth))
	fees("POST /api/payments", s.tutorsOnly(s.handleAddPayment))
	fees("DELETE /api/payments/{id}", s.tutorsOnly(s.handleDeletePayment))
	fees("GET /api/payments/received", s.tutorsOnly(s.handleReceived))
	fees("GET /api/payments/mine", s.handleMyPayments)

	files := s.mount(gated, module.Files)
	files("GET /api/files", s.handleListFiles)
	files("POST /api/files", s.handleUploadFile)
	files("GET /api/files/{id}/download", s.handleDownloadFile)
	files("POST /api/files/{id}/verify", s.handleVerifyFile)
	files("DELETE /api/files/{id}", s.handleDeleteFile)

	board := s.mount(gated, module.Board)
	board("GET /api/board/marks", s.handleBoardMarks)
	board("POST /api/board/marks", s.handleDrawStroke)
	board("DELETE /api/board/marks/{id}", s.handleEraseStroke)
	board("POST /api/board/clear", s.tutorsOnly(s.handleClearBoard))

	study := s.mount(gated, module.Study)
	study("POST /api/sessions", s.handleStartSession)
	study("GET /api/sessions", s.handleListSessions)
	study("GET /api/sessions/current", s.handleCurrentSession)
	study("POST /api/sessions/{id}/pause", s.handlePauseSession)
	study("POST /api/sessions/{id}/resume", s.handleResumeSession)
	study("POST /api/sessions/{id}/end", s.handleEndSession)
	study("GET /api/goals", s.handleListGoals)
	study("POST /api/goals", s.handleCreateGoal)
	study("PATCH /api/goals/{id}", s.handleUpdateGoal)
	study("POST /api/goals/{id}/complete", s.handleCompleteGoal)
	study("POST /api/goals/{id}/reopen", s.handleReopenGoal)
	study("DELETE /api/goals/{id}", s.handleDeleteGoal)
	study("GET /api/insights", s.handleInsights)
	study("POST /api/focus", s.handleStartFocus)
	study("GET /api/focus/current", s.handleCurrentFocus)
	study("POST /api/focus/{id}/finish", s.handleFinishFocus)
	study("POST /api/focus/{id}/stop", s.handleStopFocus)

	s.watch.routes, s.watch.protected = mux, gated
	return s.withRequestLogging(s.withMetrics(s.withCORS(mux)))
}
