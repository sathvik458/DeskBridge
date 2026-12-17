import type {
  Device,
  ServerStatus,
  Session,
  Goal,
  Message,
  MessageKind,
  SharedFile,
  IntegrityCheck,
  Shelf,
  Mark,
  BoardPage,
  Pen,
  Me,
  Insights,
  FocusState,
  FocusRun,
  FocusIdle,
  FocusKind,
  NoticeList,
  NoticeSettings,
  NoticeSwitch,
  Thread,
  Student,
  SetupCode,
  NewStudent,
  StudentEdit,
  ClassPlan,
  ClassForm,
  Sitting,
  Meeting,
  Material,
  Payment,
  FeeSheet,
  Received,
  Workspace,
  Work,
  WorkForm,
  Attempt,
  GivenAnswer,
  ResultRow,
  SimilarPair,
} from './types'

const base = import.meta.env.VITE_API_BASE ?? ''

export class RequestFailed extends Error {
  constructor(readonly status: number, message: string) {
    super(message)
    this.name = 'RequestFailed'
  }
}

const guardCookie = 'deskbridge_guard'
const guardHeader = 'X-Deskbridge-Guard'

// The server sets this cookie deliberately readable so it can be copied into a
// header. A page on another origin can make the browser send the cookie but
// cannot read it, which is the whole of the CSRF defence.
function guard(): string {
  const hit = document.cookie.split('; ').find((c) => c.startsWith(guardCookie + '='))
  return hit ? decodeURIComponent(hit.slice(guardCookie.length + 1)) : ''
}

const safe = new Set(['GET', 'HEAD', 'OPTIONS'])

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const method = (init?.method ?? 'GET').toUpperCase()

  const response = await fetch(base + path, {
    ...init,
    credentials: 'include',
    headers: {
      'Content-Type': 'application/json',
      ...(safe.has(method) ? {} : { [guardHeader]: guard() }),
      ...init?.headers,
    },
  })

  if (!response.ok) {
    let message = `request failed with ${response.status}`
    try {
      const body = await response.json()
      if (body?.error) message = body.error
    } catch {
      // the server did not send our error shape; the status is all we have
    }
    throw new RequestFailed(response.status, message)
  }

  if (response.status === 204) return null as T

  return response.json() as Promise<T>
}

export const api = {
  me: () => request<Me>('/api/auth/me'),
  signIn: (username: string, password: string, label: string) =>
    request<Me>('/api/auth/signin', {
      method: 'POST',
      body: JSON.stringify({ username, password, label }),
    }),
  claim: (username: string, password: string, label: string) =>
    request<Me>('/api/auth/claim', {
      method: 'POST',
      body: JSON.stringify({ username, password, label }),
    }),
  signOut: () => request<void>('/api/auth/signout', { method: 'POST' }),
  changePassword: (current: string, next: string) =>
    request<Me>('/api/auth/password', {
      method: 'POST',
      body: JSON.stringify({ current, next }),
    }),

  status: () => request<ServerStatus>('/api/status'),
  devices: () => request<Device[]>('/api/devices'),
  device: (id: string) => request<Device>(`/api/devices/${encodeURIComponent(id)}`),
  heartbeat: (id: string) =>
    request<void>(`/api/devices/${encodeURIComponent(id)}/heartbeat`, { method: 'POST' }),

  currentSession: () => request<Session | null>('/api/sessions/current'),
  sessions: () => request<Session[]>('/api/sessions'),
  startSession: (subject: string, topic: string | null) =>
    request<Session>('/api/sessions', {
      method: 'POST',
      body: JSON.stringify({ subject, topic }),
    }),
  pauseSession: (id: string) => request<Session>(`/api/sessions/${id}/pause`, { method: 'POST' }),
  resumeSession: (id: string) => request<Session>(`/api/sessions/${id}/resume`, { method: 'POST' }),
  endSession: (id: string) => request<Session>(`/api/sessions/${id}/end`, { method: 'POST' }),

  goals: (date?: string) => request<Goal[]>(date ? `/api/goals?date=${date}` : '/api/goals'),
  createGoal: (subject: string, topic: string | null, targetMinutes: number, goalDate?: string) =>
    request<Goal>('/api/goals', {
      method: 'POST',
      body: JSON.stringify({
        subject,
        topic,
        target_minutes: targetMinutes,
        ...(goalDate ? { goal_date: goalDate } : {}),
      }),
    }),
  completeGoal: (id: string) => request<Goal>(`/api/goals/${id}/complete`, { method: 'POST' }),
  reopenGoal: (id: string) => request<Goal>(`/api/goals/${id}/reopen`, { method: 'POST' }),
  deleteGoal: (id: string) => request<void>(`/api/goals/${id}`, { method: 'DELETE' }),

  // A student always reads their own thread; the tutor names the student.
  messages: (student?: string) => request<Message[]>('/api/messages' + forStudent(student)),
  unreadMessages: () => request<Message[]>('/api/messages/unread'),
  threads: () => request<Thread[]>('/api/threads'),
  // Who sent it comes from the sign-in on the server, never from the body.
  sendMessage: (body: string, kind: MessageKind = 'message', extra: { student_id?: string; proposed_at?: string } = {}) =>
    request<Message>('/api/messages', {
      method: 'POST',
      body: JSON.stringify({ body, kind, ...extra }),
    }),
  announce: (body: string, students: string[] = []) =>
    request<{ sent: number }>('/api/announcements', { method: 'POST', body: JSON.stringify({ body, students }) }),
  acceptTime: (id: string, minutes: number, joinLink: string | null) =>
    request<ClassPlan>(`/api/messages/${id}/accept`, {
      method: 'POST',
      body: JSON.stringify({ minutes, zone: localZone(), join_link: joinLink }),
    }),
  markMessageRead: (id: string) => request<Message>(`/api/messages/${id}/read`, { method: 'POST' }),
  markAllMessagesRead: (student?: string) =>
    request<{ marked: number }>('/api/messages/read' + forStudent(student), { method: 'POST' }),

  join: (username: string, code: string, password: string, label: string) =>
    request<Me>('/api/auth/join', { method: 'POST', body: JSON.stringify({ username, code, password, label }) }),
  students: (archived = false) => request<Student[]>(archived ? '/api/students?archived=1' : '/api/students'),
  addStudent: (s: NewStudent) => request<SetupCode>('/api/students', { method: 'POST', body: JSON.stringify(s) }),
  editStudent: (id: string, edit: StudentEdit) =>
    request<Student>(`/api/students/${id}`, { method: 'PATCH', body: JSON.stringify(edit) }),
  newCode: (id: string) => request<SetupCode>(`/api/students/${id}/code`, { method: 'POST' }),

  classes: () => request<ClassPlan[]>('/api/classes'),
  addClass: (form: ClassForm) => request<ClassPlan>('/api/classes', { method: 'POST', body: JSON.stringify(form) }),
  editClass: (id: string, form: ClassForm) =>
    request<ClassPlan>(`/api/classes/${id}`, { method: 'PUT', body: JSON.stringify(form) }),
  endClass: (id: string) => request<void>(`/api/classes/${id}`, { method: 'DELETE' }),
  meetings: (from: Date, to: Date) =>
    request<Sitting[]>(`/api/meetings?from=${encodeURIComponent(from.toISOString())}&to=${encodeURIComponent(to.toISOString())}`),
  meeting: (id: string) => request<Meeting>(`/api/meetings/${id}`),
  joinMeeting: (id: string) => request<{ join_link: string | null }>(`/api/meetings/${id}/join`, { method: 'POST' }),
  mark: (id: string, student: string, present: boolean) =>
    request<void>(`/api/meetings/${id}/attendance`, {
      method: 'POST',
      body: JSON.stringify({ student_id: student, present }),
    }),
  cancelMeeting: (id: string, cancelled: boolean) =>
    request<void>(`/api/meetings/${id}/cancel`, { method: 'POST', body: JSON.stringify({ cancelled }) }),

  library: () => request<Material[]>('/api/library'),
  materials: (meeting: string) => request<Material[]>(`/api/meetings/${meeting}/materials`),
  startRecording: (meeting: string, contentType: string, title = '') =>
    request<Material>(`/api/meetings/${meeting}/recordings`, {
      method: 'POST',
      body: JSON.stringify({ content_type: contentType, title }),
    }),
  finishRecording: (id: string) => request<Material | null>(`/api/materials/${id}/finish`, { method: 'POST' }),
  deleteMaterial: (id: string) => request<void>(`/api/materials/${id}`, { method: 'DELETE' }),
  viewURL: (id: string) => `${base}/api/materials/${id}/view`,

  feeSheet: (month: string) => request<FeeSheet>(`/api/payments?month=${month}`),
  addPayment: (p: Partial<Payment> & { student_id: string; amount_minor: number }) =>
    request<Payment>('/api/payments', { method: 'POST', body: JSON.stringify(p) }),
  deletePayment: (id: string) => request<void>(`/api/payments/${id}`, { method: 'DELETE' }),
  received: (months = 12) => request<Received[]>(`/api/payments/received?months=${months}`),
  myPayments: () => request<Payment[]>('/api/payments/mine'),

  workspace: () => request<Workspace>('/api/workspace'),
  rename: (words: Partial<Workspace['words']>) =>
    request<Workspace>('/api/workspace', { method: 'PUT', body: JSON.stringify(words) }),
  switchModule: (key: string, on: boolean) =>
    request<Workspace>(`/api/workspace/modules/${key}`, { method: 'PUT', body: JSON.stringify({ on }) }),

  classwork: () => request<Work[]>('/api/classwork'),
  work: (id: string) => request<Work>(`/api/classwork/${id}`),
  // The zone lets the server write "due Mon 7 Sep, 18:00" in the tutor's own time.
  addWork: (form: WorkForm) =>
    request<Work>(`/api/classwork?zone=${encodeURIComponent(localZone())}`, { method: 'POST', body: JSON.stringify(form) }),
  saveWork: (id: string, form: WorkForm) =>
    request<Work>(`/api/classwork/${id}?zone=${encodeURIComponent(localZone())}`, { method: 'PUT', body: JSON.stringify(form) }),
  publishWork: (id: string) =>
    request<Work>(`/api/classwork/${id}/publish?zone=${encodeURIComponent(localZone())}`, { method: 'POST' }),
  duplicateWork: (id: string) => request<Work>(`/api/classwork/${id}/duplicate`, { method: 'POST' }),
  removeWork: (id: string) => request<void>(`/api/classwork/${id}`, { method: 'DELETE' }),
  releaseMarks: (id: string) => request<void>(`/api/classwork/${id}/release`, { method: 'POST' }),
  results: (id: string) => request<ResultRow[]>(`/api/classwork/${id}/results`),
  paperURL: (id: string) => `${base}/api/classwork/${id}/paper`,
  similar: (id: string) => request<SimilarPair[]>(`/api/classwork/${id}/similar`),

  startWork: (id: string) => request<Attempt>(`/api/classwork/${id}/start`, { method: 'POST' }),
  attempt: (id: string) => request<Attempt>(`/api/attempts/${id}`),
  saveAnswer: (attempt: string, question: string, answer: { picked?: number[]; text?: string }) =>
    request<void>(`/api/attempts/${attempt}/answers/${question}`, { method: 'PUT', body: JSON.stringify(answer) }),
  answerFileURL: (attempt: string, question: string) => `${base}/api/attempts/${attempt}/answers/${question}/file`,
  logEvent: (attempt: string, kind: string) =>
    request<{ leaves: number; submitted: boolean }>(`/api/attempts/${attempt}/events`, {
      method: 'POST',
      body: JSON.stringify({ kind }),
      keepalive: true,
    }),
  submitWork: (attempt: string) => request<Attempt>(`/api/attempts/${attempt}/submit`, { method: 'POST' }),
  unsubmitWork: (attempt: string) => request<void>(`/api/attempts/${attempt}/unsubmit`, { method: 'POST' }),
  grade: (
    attempt: string,
    marks: { question_id: string; points: number; note?: string | null }[],
    feedback: string | null,
    finish: boolean,
  ) => request<Attempt>(`/api/attempts/${attempt}/grade`, { method: 'POST', body: JSON.stringify({ marks, feedback, finish }) }),
  retake: (attempt: string) => request<void>(`/api/attempts/${attempt}/retake`, { method: 'POST' }),

  files: (category?: Shelf) =>
    request<SharedFile[]>(category ? `/api/files?category=${category}` : '/api/files'),
  deleteFile: (id: string) => request<void>(`/api/files/${id}`, { method: 'DELETE' }),
  verifyFile: (id: string) => request<IntegrityCheck>(`/api/files/${id}/verify`, { method: 'POST' }),
  downloadURL: (id: string) => `${base}/api/files/${id}/download`,

  boardSince: (since: number) => request<BoardPage>(`/api/board/marks?since=${since}`),
  drawStroke: (ink: Pen, thickness: number, path: number[]) =>
    request<Mark>('/api/board/marks', {
      method: 'POST',
      body: JSON.stringify({ ink, thickness, path }),
    }),
  eraseStroke: (id: string) => request<Mark>(`/api/board/marks/${id}`, { method: 'DELETE' }),
  clearBoard: () => request<Mark>('/api/board/clear', { method: 'POST' }),

  focus: () => request<FocusState>(`/api/focus/current?zone=${encodeURIComponent(localZone())}`),
  startFocus: (kind: FocusKind, sessionID: string | null = null) =>
    request<FocusRun>(`/api/focus?zone=${encodeURIComponent(localZone())}`, {
      method: 'POST',
      body: JSON.stringify({ kind, session_id: sessionID }),
    }),
  finishFocus: (id: string) =>
    request<FocusIdle>(`/api/focus/${id}/finish?zone=${encodeURIComponent(localZone())}`, { method: 'POST' }),
  stopFocus: (id: string) =>
    request<FocusIdle>(`/api/focus/${id}/stop?zone=${encodeURIComponent(localZone())}`, { method: 'POST' }),

  notices: () => request<NoticeList>('/api/notices'),
  markNoticesSeen: () => request<{ marked: number }>('/api/notices/seen', { method: 'POST' }),
  noticeSettings: () => request<NoticeSettings>('/api/notices/settings'),
  setNoticeSwitch: (kind: string, on: boolean) =>
    request<NoticeSwitch>(`/api/notices/settings/${encodeURIComponent(kind)}`, {
      method: 'PUT',
      body: JSON.stringify({ on }),
    }),

  insights: (days: number) =>
    request<Insights>(`/api/insights?days=${days}&zone=${encodeURIComponent(localZone())}`),
}

function forStudent(student?: string): string {
  return student ? `?student=${encodeURIComponent(student)}` : ''
}

// The browser knows its own zone; the server needs it to decide which local day a
// session belongs to.
export function localZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
  } catch {
    return 'UTC'
  }
}

// fetch cannot report how much of a request body has gone out, so the one call that
// needs a progress bar is the one call that still uses XMLHttpRequest.
export function uploadFile(
  file: File,
  category: Shelf,
  onProgress: (fraction: number) => void,
): { done: Promise<SharedFile>; abort: () => void } {
  const wire = new XMLHttpRequest()

  const done = new Promise<SharedFile>((resolve, reject) => {
    const form = new FormData()
    form.append('category', category)
    form.append('file', file)

    wire.upload.onprogress = (event) => {
      if (event.lengthComputable) onProgress(event.loaded / event.total)
    }

    wire.onload = () => {
      if (wire.status >= 200 && wire.status < 300) {
        resolve(JSON.parse(wire.responseText) as SharedFile)
        return
      }

      let message = `upload failed with ${wire.status}`
      try {
        const body = JSON.parse(wire.responseText)
        if (body?.error) message = body.error
      } catch {
        // the server did not send our error shape; the status is all we have
      }
      reject(new RequestFailed(wire.status, message))
    }

    wire.onerror = () => reject(new RequestFailed(0, 'the server could not be reached'))
    wire.onabort = () => reject(new RequestFailed(0, 'upload cancelled'))

    wire.open('POST', base + '/api/files')
    wire.withCredentials = true
    wire.setRequestHeader(guardHeader, guard())
    wire.send(form)
  })

  return { done, abort: () => wire.abort() }
}

// One MediaRecorder chunk, raw. Both 200 and 409 carry the server's piece count,
// so the recorder always knows where to resume.
export async function sendPiece(id: string, n: number, piece: Blob): Promise<{ ok: boolean; pieces: number }> {
  const response = await fetch(`${base}/api/materials/${id}/pieces/${n}`, {
    method: 'PUT',
    credentials: 'include',
    headers: { [guardHeader]: guard(), 'Content-Type': 'application/octet-stream' },
    body: piece,
  })

  const body = await response.json().catch(() => ({}))
  if (response.ok || response.status === 409) {
    return { ok: response.ok, pieces: Number(body?.pieces ?? n) }
  }
  throw new RequestFailed(response.status, body?.error ?? `piece failed with ${response.status}`)
}

export function uploadMaterial(
  meeting: string,
  file: File,
  title: string,
  onProgress: (fraction: number) => void,
): { done: Promise<Material>; abort: () => void } {
  const form = new FormData()
  form.append('title', title)
  form.append('file', file)
  return sendForm<Material>(`/api/meetings/${meeting}/materials`, form, onProgress)
}

function sendForm<T>(path: string, form: FormData, onProgress: (fraction: number) => void, method = 'POST') {
  const wire = new XMLHttpRequest()

  const done = new Promise<T>((resolve, reject) => {
    wire.upload.onprogress = (event) => {
      if (event.lengthComputable) onProgress(event.loaded / event.total)
    }
    wire.onload = () => {
      if (wire.status >= 200 && wire.status < 300) {
        resolve(JSON.parse(wire.responseText) as T)
        return
      }
      let message = `upload failed with ${wire.status}`
      try {
        message = JSON.parse(wire.responseText)?.error ?? message
      } catch {
        // not our error shape
      }
      reject(new RequestFailed(wire.status, message))
    }
    wire.onerror = () => reject(new RequestFailed(0, 'the server could not be reached'))
    wire.onabort = () => reject(new RequestFailed(0, 'upload cancelled'))

    wire.open(method, base + path)
    wire.withCredentials = true
    wire.setRequestHeader(guardHeader, guard())
    wire.send(form)
  })

  return { done, abort: () => wire.abort() }
}

export function putFile<T>(path: string, file: File, onProgress: (fraction: number) => void) {
  const form = new FormData()
  form.append('file', file)
  return sendForm<T>(path, form, onProgress, 'PUT')
}

export const uploadPaper = (id: string, file: File, onProgress: (f: number) => void) =>
  putFile<Work>(`/api/classwork/${id}/paper`, file, onProgress)

export const handInFile = (attempt: string, question: string, file: File, onProgress: (f: number) => void) =>
  putFile<GivenAnswer>(`/api/attempts/${attempt}/answers/${question}/file`, file, onProgress)
