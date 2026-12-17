export type DeviceKind = 'server' | 'laptop' | 'phone' | 'desktop'
export type DeviceStatus = 'online' | 'offline' | 'unknown'

export interface Device {
  id: string
  user_id: string | null
  name: string
  kind: DeviceKind
  status: DeviceStatus
  last_seen_at: string | null
  created_at: string
  updated_at: string
}

export interface ServerStatus {
  status: string
  version: string
  started_at: string
  uptime_seconds: number
  uptime: string
  go_version: string
  platform: string
}

export interface ApiError {
  error: string
}

export type SessionStatus = 'active' | 'paused' | 'completed' | 'abandoned'

export interface Session {
  id: string
  subject: string
  topic: string | null
  status: SessionStatus
  started_at: string
  ended_at: string | null
  elapsed_seconds: number
  server_time: string
}

export interface Goal {
  id: string
  subject: string
  topic: string | null
  target_minutes: number
  goal_date: string
  done: boolean
  completed_at: string | null
  session_id: string | null
}

export type MessageKind = 'message' | 'help_request' | 'timing_request' | 'announcement'
export type Sender = 'tutor' | 'student'

export interface Message {
  id: string
  student_id: string
  from: Sender
  sender_id: string
  kind: MessageKind
  body: string
  session_id: string | null
  proposed_at: string | null
  read: boolean
  created_at: string
}

export interface Thread {
  student_id: string
  name: string
  unread: number
  last: Message | null
}

export type Shelf = 'notes' | 'homework' | 'images' | 'documents' | 'resources' | 'other'

export const shelves: Shelf[] = ['notes', 'homework', 'images', 'documents', 'resources', 'other']

export interface SharedFile {
  id: string
  name: string
  category: Shelf
  size_bytes: number
  checksum: string
  created_at: string
}

export interface IntegrityCheck {
  id: string
  intact: boolean
  expected: string
  found: string
}

export type MarkKind = 'draw' | 'erase' | 'clear'

export const pens = ['#1E1E1E', '#C84B31', '#3B6E5B', '#1F4257'] as const
export type Pen = (typeof pens)[number]

export interface Mark {
  seq: number
  id: string
  kind: MarkKind
  by: Sender
  target_id?: string
  ink?: Pen
  thickness?: number
  path?: number[]
  created_at: string
}

export interface BoardPage {
  marks: Mark[]
  cursor: number
  more: boolean
}

export interface Me {
  id: string
  username: string
  display_name: string
  role: Sender
}

export interface StudyDay {
  date: string
  seconds: number
  sessions: number
}

export interface SubjectTotal {
  name: string
  seconds: number
  sessions: number
}

export interface Insights {
  days: StudyDay[]
  subjects: SubjectTotal[]
  total_seconds: number
  best_day: StudyDay
  streak: number
  session_count: number
  goals_set: number
  goals_done: number
  zone: string
}

export type FocusKind = 'focus' | 'short_break' | 'long_break'

export interface FocusRun {
  running: boolean
  id: string
  kind: FocusKind
  session_id: string | null
  planned_seconds: number
  left_seconds: number
  started_at: string
  server_time: string
  done_today: number
  into_round: number
  up_next: FocusKind
}

export interface FocusIdle {
  running: boolean
  done_today: number
  into_round: number
  up_next: FocusKind
}

export type FocusState = FocusRun | FocusIdle

export interface Notice {
  id: string
  kind: string
  line: string
  times: number
  made_at: string
  seen: boolean
}

export interface NoticeList {
  notices: Notice[]
  unseen: number
}

export interface NoticeSwitch {
  kind: string
  on: boolean
}

export interface NoticeSettings {
  switches: NoticeSwitch[]
}

export interface Student {
  id: string
  username: string
  name: string
  phone: string | null
  fee_minor: number
  currency: string
  joined_on: string
  note: string | null
  claimed: boolean
  code_live: boolean
  archived: boolean
}

export interface SetupCode {
  student: Student
  setup_code: string
  expires_at: string
}

export interface NewStudent {
  name: string
  username?: string
  phone?: string | null
  fee_minor: number
  currency?: string
  joined_on?: string
  note?: string | null
}

export interface StudentEdit {
  name?: string
  phone?: string | null
  fee_minor?: number
  currency?: string
  note?: string | null
  archived?: boolean
}

export interface ClassPlan {
  id: string
  title: string
  days: number[]
  starts_at: string
  minutes: number
  zone: string
  first_day: string
  last_day: string | null
  join_link?: string | null
  everyone: boolean
  students: string[]
}

export type ClassForm = Omit<ClassPlan, 'id' | 'everyone'>

export type SittingState = 'upcoming' | 'soon' | 'live' | 'over' | 'cancelled'

export interface Sitting {
  id: string
  class_id: string
  title: string
  starts_at: string
  ends_at: string
  state: SittingState
  present?: number
  expected?: number
  attended: boolean
  join_link?: string | null
  can_join: boolean
  cancelled: boolean
}

export interface Seat {
  student_id: string
  name: string
  present: boolean
  how: 'joined' | 'marked' | null
  joined_at: string | null
}

export interface Meeting extends Sitting {
  register?: Seat[]
}

export interface Material {
  id: string
  meeting_id: string
  kind: 'note' | 'recording'
  title: string
  content_type: string
  size_bytes: number
  pieces: number
  state: 'writing' | 'ready'
  created_at: string
  class_title?: string
  held_at?: string
}

export type PayMethod = 'cash' | 'upi' | 'bank' | 'card' | 'other'
export const payMethods: PayMethod[] = ['cash', 'upi', 'bank', 'card', 'other']

export interface Payment {
  id: string
  student_id: string
  amount_minor: number
  currency: string
  method: PayMethod
  paid_on: string
  for_month: string
  note: string | null
}

export interface FeeLine {
  student_id: string
  name: string
  fee_minor: number
  currency: string
  paid_minor: number
  status: 'paid' | 'partial' | 'unpaid' | 'free'
  payments: Payment[]
}

export interface FeeSheet {
  month: string
  lines: FeeLine[]
  totals: { currency: string; due_minor: number; paid_minor: number }[]
}

export interface Received {
  month: string
  totals: Record<string, number>
}

export interface WorkspaceModule {
  key: string
  name: string
  about: string
  on: boolean
  needs: string[]
}

export interface Workspace {
  words: { name: string; teacher: string; student: string }
  modules: WorkspaceModule[]
}

export type QuestionKind = 'choice' | 'multi' | 'short' | 'long' | 'file'
export type WorkKind = 'assignment' | 'test'
export type ResultsPolicy = 'on_submit' | 'after_due' | 'manual'
export type WorkStatus = 'assigned' | 'in_progress' | 'missing' | 'turned_in' | 'graded'

export interface Question {
  id: string
  kind: QuestionKind
  prompt: string
  choices: string[]
  correct?: number[]
  accepted?: string[]
  points: number
}

export interface GivenAnswer {
  question_id: string
  picked: number[] | null
  text: string | null
  file: string | null
  file_size?: number
  points?: number | null
  note?: string | null
}

export interface Attempt {
  id: string
  student_id: string
  student_name: string
  started_at: string
  deadline_at: string | null
  submitted_at: string | null
  late: boolean
  auto: boolean
  leaves: number
  score: number | null
  graded: boolean
  feedback: string | null
  server_time: string
  answers?: GivenAnswer[]
  events?: { kind: string; at: string }[]
}

export interface Work {
  id: string
  kind: WorkKind
  state: 'draft' | 'published'
  title: string
  instructions: string
  opens_at: string | null
  due_at: string | null
  late_until: string | null
  closes_at: string | null
  minutes: number
  everyone: boolean
  students?: string[]
  shuffle: boolean
  results: ResultsPolicy
  max_leaves: number
  paper: string | null
  released: boolean
  points: number
  questions?: Question[]
  assigned?: number
  submitted?: number
  to_mark?: number
  status?: WorkStatus
  attempt?: Attempt
}

export interface QuestionDraft {
  kind: QuestionKind
  prompt: string
  choices: string[]
  correct: number[]
  accepted: string[]
  points: number
}

export interface WorkForm {
  kind: WorkKind
  title: string
  instructions: string
  opens_at: string | null
  due_at: string | null
  late_until: string | null
  minutes: number
  students: string[]
  shuffle: boolean
  results: ResultsPolicy
  max_leaves: number
  questions?: QuestionDraft[]
}

export interface ResultRow {
  student_id: string
  name: string
  status: WorkStatus
  attempt: Attempt | null
}

export interface SimilarPair {
  question_id: string
  question: number
  a: { id: string; name: string }
  b: { id: string; name: string }
  score: number
  jaccard: number
  shared: string
}
