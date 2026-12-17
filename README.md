# Deskbridge

[![ci](https://github.com/sathvik458/DeskBridge/actions/workflows/ci.yml/badge.svg)](https://github.com/sathvik458/DeskBridge/actions/workflows/ci.yml)

**A teaching desk for online tutors.** One tutor, many students: classes, reminders,
attendance, recordings, homework, tests and fees in one place, on one small server.

Most tutors run on WhatsApp, a Meet link and a notebook of who paid. Deskbridge keeps
the parts that work (the tutor's own Meet or Zoom link) and replaces the notebook.

## What a tutor gets

| | |
|---|---|
| **Roster** | Add a student with a fee; they join with a one-time setup code. No signup page. |
| **Classes** | Weekly plans or one-offs, DST-correct, with reminders 5 minutes before and at the start |
| **Attendance** | Counted when a student presses Join; the tutor can correct it by hand |
| **Recordings and notes** | Recorded in the browser or uploaded, shared with students who missed class |
| **Classwork** | Assignments with a due date, timed tests in a locked-down test mode, MCQ, written or PDF answers, auto-marking |
| **Answer checks** | Flags written answers that share too much wording (optional module) |
| **Messages** | One thread per student; students can ask for a class timing and the tutor books it in one click |
| **Fees** | Monthly fee per student, record who paid and how, monthly totals |
| **Study tools** | Sessions, daily goals, focus timer, shared whiteboard, files, insights |

Every feature group is a **module** the workspace can switch off, so the same server
can serve a tuition centre, a coaching class or a single teacher without clutter.

## Engineering highlights

- **One Go binary, one SQLite file, one dependency.** The driver is pure Go, so the
  server cross-compiles to Linux, macOS and Windows with no C toolchain.
- **Correct under concurrency.** Test hand-ins, reminder bells and setup codes are
  compare-and-set updates, so a double click or a second server can't act twice.
- **Live without fragility.** Server-sent events carry a nudge, not data; if the stream
  drops, clients re-fetch and nothing is lost.
- **Near-copy detection.** Shingled answers compared by containment, switching to
  MinHash + LSH for large classes: 2,000 answers in 69 ms instead of 1.92 s
  (measured benchmark, `internal/similar`).
- **Observable.** A Prometheus `/metrics` endpoint (route latency, sign-in refusals,
  database pool waits), alert rules in `ops/monitoring`, and a load tool in
  `cmd/deskbridge-load`.
- **Security reviewed.** Hashed setup codes, rate-limited sign-in, CSRF protection,
  per-student scoping in SQL, strict security headers.
- **Tested.** 560+ Go tests run with the race detector on every push, plus frontend
  unit tests.

## Run it

Requires Go 1.25+ and Node 22+.

```
cd frontend && npm ci && npm run build
cd ../backend && go run ./cmd/deskbridge-server
```

Open http://localhost:8080. On a fresh server, the `tutor` account picks its password
on the sign-in page; students are added from inside the app.

Or download a build from [Releases](https://github.com/sathvik458/DeskBridge/releases),
unpack it, and run `DESKBRIDGE_WEB_PATH=web ./deskbridge-server`.

### Configuration

| Variable | Default | Meaning |
|---|---|---|
| `DESKBRIDGE_ADDR` | `localhost:8080` | Address the server binds to |
| `DESKBRIDGE_DB_PATH` | `deskbridge.db` | SQLite file |
| `DESKBRIDGE_FILES_PATH` | `data/files` | Uploaded files and recordings |
| `DESKBRIDGE_WEB_PATH` | `../frontend/dist` | Built frontend |
| `DESKBRIDGE_ALLOWED_ORIGIN` | `http://localhost:5173` | The one origin allowed to call the API |
| `DESKBRIDGE_SECURE_COOKIES` | `false` | Set on any deployment served over HTTPS |
| `DESKBRIDGE_METRICS_TOKEN` | unset | Bearer token for `/metrics`; unset means local requests only |
| `DESKBRIDGE_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `DESKBRIDGE_SHUTDOWN_GRACE` | `10s` | How long in-flight requests may finish |
| `DESKBRIDGE_BUSY_TIMEOUT` | `5s` | How long to wait for a database write lock |

## Tests

```
cd backend && go test -race ./...
cd frontend && npm test
```

## Layout

```
backend/    Go server: API, store, migrations, workers, metrics
frontend/   React + TypeScript app
ops/        Prometheus config and alert rules
.github/    CI and release workflows
```

## Status

In active development. Next: an Android app (Kotlin, Jetpack Compose) with push
reminders and a pinned test mode.

## License

MIT
