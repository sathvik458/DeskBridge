package metrics

import (
	"strings"
	"sync"
	"testing"
)

func scrape(t *testing.T, r *Registry) string {
	t.Helper()
	var b strings.Builder
	if err := r.Write(&b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestCountersAddUpUnderLoad(t *testing.T) {
	r := New()
	c := r.Counter("requests_total", "Requests.")

	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 200 {
				c.Add(1, "code", "200")
			}
		}()
	}
	wg.Wait()

	if out := scrape(t, r); !strings.Contains(out, `requests_total{code="200"} 10000`) {
		t.Errorf("got:\n%s", out)
	}
}

func TestHistogramBucketsAreCumulative(t *testing.T) {
	r := New()
	buckets := []float64{0.01, 0.1, 1}
	h := r.Histogram("latency_seconds", "Latency.", buckets)
	for _, v := range []float64{0.005, 0.05, 0.05, 0.5, 3} {
		h.Observe(v, "route", "GET /x")
	}

	out := scrape(t, r)
	for _, want := range []string{
		`latency_seconds_bucket{route="GET /x",le="0.01"} 1`,
		`latency_seconds_bucket{route="GET /x",le="0.1"} 3`,
		`latency_seconds_bucket{route="GET /x",le="1"} 4`,
		`latency_seconds_bucket{route="GET /x",le="+Inf"} 5`,
		`latency_seconds_count{route="GET /x"} 5`,
		`latency_seconds_sum{route="GET /x"} 3.605`,
		"# TYPE latency_seconds histogram",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestGaugesAreReadAtScrapeTime(t *testing.T) {
	r := New()
	n := 3.0
	r.Gauge("streams_open", "Open streams.", func() float64 { return n })
	n = 7
	if out := scrape(t, r); !strings.Contains(out, "streams_open 7") {
		t.Errorf("got:\n%s", out)
	}
}

func TestLabelValuesAreEscaped(t *testing.T) {
	r := New()
	r.Counter("x_total", "X.").Add(1, "path", "a\"b\nc")
	if out := scrape(t, r); !strings.Contains(out, `x_total{path="a\"b\nc"} 1`) {
		t.Errorf("got:\n%s", out)
	}
}
