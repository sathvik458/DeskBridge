package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func scrapeAs(t *testing.T, s *Server, remote, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.RemoteAddr = remote
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return fire(t, s, req)
}

func TestRequestsAreCountedByPatternNotPath(t *testing.T) {
	s := newTestServer(t, time.Now())
	h := s.Routes()

	for _, id := range []string{"a", "b", "c"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, asTutor(http.MethodGet, "/api/classwork/"+id, ""))
	}

	out := scrapeAs(t, s, "127.0.0.1:5000", "").Body.String()
	if !strings.Contains(out, `deskbridge_http_requests_total{route="GET /api/classwork/{id}",method="GET",code="404"} 3`) {
		t.Errorf("three ids should share one series:\n%s", grepLines(out, "classwork"))
	}
	if strings.Contains(out, "/api/classwork/a") {
		t.Error("a raw path leaked into a label")
	}
	if !strings.Contains(out, `deskbridge_http_request_seconds_count{route="GET /api/classwork/{id}"} 3`) {
		t.Errorf("latency not recorded:\n%s", grepLines(out, "seconds_count"))
	}
}

func TestMetricsStayOffThePublicInternet(t *testing.T) {
	s := newTestServer(t, time.Now())

	if rec := scrapeAs(t, s, "203.0.113.9:4000", ""); rec.Code != http.StatusNotFound {
		t.Errorf("from outside: %d", rec.Code)
	}

	proxied := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	proxied.RemoteAddr = "127.0.0.1:5000"
	proxied.Header.Set("X-Forwarded-For", "203.0.113.9")
	if rec := fire(t, s, proxied); rec.Code != http.StatusNotFound {
		t.Errorf("through a proxy: %d", rec.Code)
	}

	s.metricsToken = "s3cret"
	if rec := scrapeAs(t, s, "127.0.0.1:5000", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("token set, none sent: %d", rec.Code)
	}
	if rec := scrapeAs(t, s, "203.0.113.9:4000", "s3cret"); rec.Code != http.StatusOK {
		t.Errorf("with the token: %d", rec.Code)
	}
}

func TestRefusedSignInsAreCounted(t *testing.T) {
	s := newTestServer(t, time.Now())
	fire(t, s, guarded(httptest.NewRequest(http.MethodPost, "/api/auth/signin", strings.NewReader(`{"username":"student","password":"wrong-password-1"}`))))

	out := scrapeAs(t, s, "127.0.0.1:1", "").Body.String()
	if !strings.Contains(out, `deskbridge_signins_refused_total{reason="password"} 1`) {
		t.Errorf("got:\n%s", grepLines(out, "refused"))
	}
}

func grepLines(text, word string) string {
	var keep []string
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, word) {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}
