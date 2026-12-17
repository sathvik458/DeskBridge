// Command deskbridge-load plays a class: one tutor and many students using the
// app the way the pages do, then prints latency percentiles per route.
//
//	go run ./cmd/deskbridge-load -url http://localhost:8080 -password '…' -students 40 -for 2m
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
)

func main() {
	base := flag.String("url", "http://localhost:8080", "server to load")
	tutor := flag.String("tutor", "tutor", "tutor username")
	password := flag.String("password", "", "tutor password")
	students := flag.Int("students", 20, "students in the class")
	length := flag.Duration("for", time.Minute, "how long to run")
	think := flag.Duration("think", 3*time.Second, "pause between a student's requests, like a page polling")
	flag.Parse()

	if *password == "" {
		fmt.Fprintln(os.Stderr, "deskbridge-load: -password is required")
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if err := run(ctx, *base, *tutor, *password, *students, *length, *think); err != nil {
		fmt.Fprintln(os.Stderr, "deskbridge-load:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, base, tutorName, password string, n int, length, think time.Duration) error {
	rec := newRecorder()

	tutor := newUser(base, rec)
	if err := tutor.signIn(ctx, tutorName, password); err != nil {
		return fmt.Errorf("signing in as the tutor: %w", err)
	}

	fmt.Printf("setting up %d students…\n", n)
	class, err := setUp(ctx, tutor, base, rec, n)
	if err != nil {
		return err
	}

	fmt.Printf("running for %s…\n", length)
	runCtx, cancel := context.WithTimeout(ctx, length)
	defer cancel()

	started := time.Now()
	var wg sync.WaitGroup
	for _, s := range class.students {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.study(runCtx, class.testID, think)
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		tutor.teach(runCtx, class.testID, think)
	}()
	wg.Wait()

	rec.report(os.Stdout, time.Since(started))
	return nil
}

type class struct {
	students []*user
	testID   string
}

// setUp makes the students, a short test and a class that is live now. Joins back
// off when the sign-in rate limit says so, as a real burst of students would.
func setUp(ctx context.Context, tutor *user, base string, rec *recorder, n int) (class, error) {
	var out class

	var roster []struct {
		ID       string `json:"id"`
		Username string `json:"username"`
	}
	if err := tutor.call(ctx, "GET", "/api/students?archived=1", nil, &roster); err != nil {
		return out, fmt.Errorf("reading the roster: %w", err)
	}
	have := map[string]string{}
	for _, s := range roster {
		have[s.Username] = s.ID
	}

	for i := range n {
		username := fmt.Sprintf("load%03d", i+1)
		var made struct {
			Student struct {
				ID string `json:"id"`
			} `json:"student"`
			Code string `json:"setup_code"`
		}

		var err error
		if id, ok := have[username]; ok {
			err = tutor.call(ctx, "POST", "/api/students/"+id+"/code", nil, &made)
		} else {
			err = tutor.call(ctx, "POST", "/api/students", map[string]any{"name": "Load " + strconv.Itoa(i+1), "username": username, "fee_minor": 100000}, &made)
		}
		if err != nil {
			return out, fmt.Errorf("adding %s: %w", username, err)
		}

		s := newUser(base, rec)
		if err := s.join(ctx, username, made.Code, "load-pass-"+username); err != nil {
			return out, fmt.Errorf("%s joining: %w", username, err)
		}
		out.students = append(out.students, s)
	}

	now := time.Now()
	var test struct {
		ID string `json:"id"`
	}
	err := tutor.call(ctx, "POST", "/api/classwork", map[string]any{
		"kind": "test", "title": "Load test " + now.Format("15:04:05"), "due_at": now.Add(3 * time.Hour), "minutes": 120,
		"results": "on_submit",
		"questions": []map[string]any{
			{"kind": "choice", "prompt": "2 + 2?", "choices": []string{"3", "4"}, "correct": []int{1}, "points": 1},
			{"kind": "short", "prompt": "Capital of France?", "accepted": []string{"Paris"}, "points": 1},
			{"kind": "long", "prompt": "Explain refraction.", "points": 5},
		},
	}, &test)
	if err == nil {
		err = tutor.call(ctx, "POST", "/api/classwork/"+test.ID+"/publish", nil, nil)
	}
	if err != nil {
		return out, fmt.Errorf("making the test: %w", err)
	}
	out.testID = test.ID

	start := now.Add(-5 * time.Minute).UTC()
	err = tutor.call(ctx, "POST", "/api/classes", map[string]any{
		"title": "Load class", "days": []int{0, 1, 2, 3, 4, 5, 6}, "starts_at": start.Format("15:04"), "minutes": 180,
		"zone": "UTC", "first_day": start.Format("2006-01-02"), "join_link": "https://meet.example.com/load",
	}, nil)
	if err != nil {
		// Classes may be switched off in this workspace; the rest still runs.
		fmt.Println("note: could not add a class:", err)
	}
	return out, nil
}

// study is what an open student tab does: poll Today and Classwork, keep a live
// stream open, take the test with autosave, and now and then send a message.
func (u *user) study(ctx context.Context, testID string, think time.Duration) {
	go u.stream(ctx)

	var attempt struct {
		ID string `json:"id"`
	}
	var questions []string

	for ctx.Err() == nil {
		switch rand.IntN(6) {
		case 0, 1:
			u.call(ctx, "GET", "/api/classwork", nil, nil)
			u.call(ctx, "GET", "/api/messages/unread", nil, nil)
		case 2:
			from, to := time.Now().Add(-12*time.Hour), time.Now().Add(7*24*time.Hour)
			u.call(ctx, "GET", "/api/meetings?from="+url.QueryEscape(from.Format(time.RFC3339))+"&to="+url.QueryEscape(to.Format(time.RFC3339)), nil, nil)
			u.call(ctx, "GET", "/api/notices", nil, nil)
		case 3:
			if attempt.ID == "" {
				u.call(ctx, "POST", "/api/classwork/"+testID+"/start", nil, &attempt)
				var w struct {
					Questions []struct {
						ID string `json:"id"`
					} `json:"questions"`
				}
				u.call(ctx, "GET", "/api/classwork/"+testID, nil, &w)
				for _, q := range w.Questions {
					questions = append(questions, q.ID)
				}
			} else if len(questions) == 3 {
				u.call(ctx, "PUT", "/api/attempts/"+attempt.ID+"/answers/"+questions[2], map[string]string{"text": "Light bends at a boundary " + strconv.Itoa(rand.IntN(1000))}, nil)
			}
		case 4:
			u.call(ctx, "GET", "/api/messages", nil, nil)
		case 5:
			if rand.IntN(5) == 0 {
				u.call(ctx, "POST", "/api/messages", map[string]string{"body": "load test message"}, nil)
			}
		}
		pause(ctx, think)
	}
}

func (u *user) teach(ctx context.Context, testID string, think time.Duration) {
	go u.stream(ctx)
	for ctx.Err() == nil {
		u.call(ctx, "GET", "/api/classwork/"+testID+"/results", nil, nil)
		u.call(ctx, "GET", "/api/threads", nil, nil)
		u.call(ctx, "GET", "/api/classwork", nil, nil)
		pause(ctx, think)
	}
}

func pause(ctx context.Context, around time.Duration) {
	// Jitter spreads the students out, the way real tabs drift apart.
	d := around/2 + time.Duration(rand.Int64N(int64(around)+1))
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

type user struct {
	base   string
	client *http.Client
	rec    *recorder
}

func newUser(base string, rec *recorder) *user {
	jar, _ := cookiejar.New(nil)
	return &user{base: strings.TrimRight(base, "/"), client: &http.Client{Jar: jar, Timeout: 30 * time.Second}, rec: rec}
}

func (u *user) guard() string {
	parsed, _ := url.Parse(u.base)
	for _, c := range u.client.Jar.Cookies(parsed) {
		if c.Name == "deskbridge_guard" {
			return c.Value
		}
	}
	return ""
}

func (u *user) signIn(ctx context.Context, username, password string) error {
	return u.withBackoff(ctx, func() error {
		return u.call(ctx, "POST", "/api/auth/signin", map[string]string{"username": username, "password": password, "label": "load test"}, nil)
	})
}

func (u *user) join(ctx context.Context, username, code, password string) error {
	return u.withBackoff(ctx, func() error {
		return u.call(ctx, "POST", "/api/auth/join", map[string]string{"username": username, "code": code, "password": password, "label": "load test"}, nil)
	})
}

var errSlowDown = errors.New("rate limited")

func (u *user) withBackoff(ctx context.Context, try func() error) error {
	if u.guard() == "" {
		u.call(ctx, "GET", "/api/status", nil, nil)
	}
	for range 20 {
		err := try()
		if !errors.Is(err, errSlowDown) {
			return err
		}
		pause(ctx, 2*time.Second)
	}
	return errSlowDown
}

// call sends one request the way the frontend does, guard header and all, and
// records how long it took under its route.
func (u *user) call(ctx context.Context, method, path string, body, into any) error {
	var payload io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		payload = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, u.base+path, payload)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if method != "GET" {
		req.Header.Set("X-Deskbridge-Guard", u.guard())
	}

	started := time.Now()
	resp, err := u.client.Do(req)
	took := time.Since(started)
	if err != nil {
		if ctx.Err() == nil {
			u.rec.add(method, path, 0, took)
		}
		return err
	}
	defer resp.Body.Close()
	u.rec.add(method, path, resp.StatusCode, took)

	if resp.StatusCode == http.StatusTooManyRequests {
		return errSlowDown
	}
	if resp.StatusCode >= 400 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("%s %s: %d %s", method, path, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	if into != nil && resp.StatusCode != http.StatusNoContent {
		return json.NewDecoder(resp.Body).Decode(into)
	}
	io.Copy(io.Discard, resp.Body)
	return nil
}

// stream holds a live connection open like an open tab does, reconnecting if it drops.
func (u *user) stream(ctx context.Context) {
	for ctx.Err() == nil {
		req, _ := http.NewRequestWithContext(ctx, "GET", u.base+"/api/live", nil)
		client := &http.Client{Jar: u.client.Jar}
		resp, err := client.Do(req)
		if err == nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
		pause(ctx, 2*time.Second)
	}
}

type recorder struct {
	mu    sync.Mutex
	times map[string][]time.Duration
	codes map[string]map[int]int
}

func newRecorder() *recorder {
	return &recorder{times: map[string][]time.Duration{}, codes: map[string]map[int]int{}}
}

func (r *recorder) add(method, path string, code int, took time.Duration) {
	key := method + " " + shape(path)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.times[key] = append(r.times[key], took)
	if r.codes[key] == nil {
		r.codes[key] = map[int]int{}
	}
	r.codes[key][code]++
}

// shape folds ids out of a path so every attempt lands on one line of the report.
func shape(path string) string {
	path, _, _ = strings.Cut(path, "?")
	parts := strings.Split(path, "/")
	for i, p := range parts {
		if len(p) >= 16 && strings.Trim(p, "0123456789abcdef") == "" {
			parts[i] = "{id}"
		}
	}
	return strings.Join(parts, "/")
}

func (r *recorder) report(w io.Writer, took time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()

	keys := make([]string, 0, len(r.times))
	total, failed := 0, 0
	for k := range r.times {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(tw, "route\tcount\terrors\tp50\tp95\tp99\tmax\t")
	for _, k := range keys {
		t := slices.Clone(r.times[k])
		slices.Sort(t)
		bad := 0
		for code, n := range r.codes[k] {
			if code == 0 || code >= 500 {
				bad += n
			}
		}
		total += len(t)
		failed += bad
		fmt.Fprintf(tw, "%s\t%d\t%d\t%s\t%s\t%s\t%s\t\n", k, len(t), bad, pct(t, 50), pct(t, 95), pct(t, 99), ms(t[len(t)-1]))
	}
	tw.Flush()

	fmt.Fprintf(w, "\n%d requests in %s (%.1f/s), %d server errors or timeouts\n", total, took.Round(time.Second), float64(total)/took.Seconds(), failed)
}

// pct is the nearest-rank percentile: with a sorted list it needs no interpolation.
func pct(sorted []time.Duration, p int) string {
	if len(sorted) == 0 {
		return "-"
	}
	i := (p*len(sorted)+99)/100 - 1
	return ms(sorted[max(0, i)])
}

func ms(d time.Duration) string {
	return strconv.FormatFloat(float64(d.Microseconds())/1000, 'f', 1, 64) + "ms"
}
