package httpapi

import (
	"crypto/subtle"
	"net"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/metrics"
)

// watch is everything the server counts about itself.
type watch struct {
	reg       *metrics.Registry
	requests  metrics.Counter
	latency   metrics.Histogram
	refused   metrics.Counter
	handIns   metrics.Counter
	inFlight  atomic.Int64
	routes    *http.ServeMux
	protected *http.ServeMux
}

func (s *Server) setUpWatch() {
	reg := metrics.New()
	s.watch = &watch{
		reg:      reg,
		requests: reg.Counter("deskbridge_http_requests_total", "Requests served, by route pattern, method and status."),
		latency:  reg.Histogram("deskbridge_http_request_seconds", "Time to serve a request, by route pattern.", metrics.LatencyBuckets),
		refused:  reg.Counter("deskbridge_signins_refused_total", "Sign-ins refused, by reason. A jump here is someone guessing passwords."),
		handIns:  reg.Counter("deskbridge_classwork_handins_total", "Attempts handed in, by how: by the student, or automatically when time or tab switches ran out."),
	}

	reg.Gauge("deskbridge_http_in_flight", "Requests being served right now.", func() float64 { return float64(s.watch.inFlight.Load()) })
	reg.Gauge("deskbridge_live_streams", "Open live-update streams, about one per open tab.", func() float64 { return float64(s.feed.Watching()) })
	reg.Gauge("deskbridge_goroutines", "Goroutines running.", func() float64 { return float64(runtime.NumGoroutine()) })
	reg.Gauge("deskbridge_heap_bytes", "Heap in use.", func() float64 {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return float64(m.HeapAlloc)
	})
	reg.Gauge("deskbridge_uptime_seconds", "Seconds since the server started.", func() float64 { return time.Since(s.startedAt).Seconds() })
}

// Metrics lets main add gauges only it can see, like the database pool.
func (s *Server) Metrics() *metrics.Registry {
	return s.watch.reg
}

// route is the pattern that matched, "GET /api/classwork/{id}", never the raw
// path. Labelling by path would make a new series for every id and grow forever.
func (s *Server) route(r *http.Request) string {
	if s.watch.routes == nil {
		return "unknown"
	}
	_, pattern := s.watch.routes.Handler(r)
	if pattern == "/api/" && s.watch.protected != nil {
		_, pattern = s.watch.protected.Handler(r)
	}
	if pattern == "" || pattern == "/api/" {
		return "unmatched"
	}
	return pattern
}

func (s *Server) withMetrics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := s.route(r)

		// A live stream stays open for hours; timing it would wreck the latency numbers.
		if route == "GET /api/live" {
			s.watch.requests.Add(1, "route", route, "method", r.Method, "code", "stream")
			next.ServeHTTP(w, r)
			return
		}

		s.watch.inFlight.Add(1)
		defer s.watch.inFlight.Add(-1)

		started := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)

		s.watch.latency.Observe(time.Since(started).Seconds(), "route", route)
		s.watch.requests.Add(1, "route", route, "method", r.Method, "code", strconv.Itoa(rec.status))
	})
}

// handleMetrics wants the token if one is set; otherwise it answers only on this
// machine and never through a proxy, where every caller looks like localhost.
func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if s.metricsToken != "" {
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.metricsToken)) != 1 {
			s.writeError(w, http.StatusUnauthorized, "metrics need the token")
			return
		}
	} else if !fromThisMachine(r) {
		s.writeError(w, http.StatusNotFound, "not found")
		return
	}

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := s.watch.reg.Write(w); err != nil {
		s.log.Error("writing metrics", "error", err)
	}
}

func fromThisMachine(r *http.Request) bool {
	if r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("Forwarded") != "" {
		return false
	}
	ip := net.ParseIP(callerHost(r))
	return ip != nil && ip.IsLoopback()
}
