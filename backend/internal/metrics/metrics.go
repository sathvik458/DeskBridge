// Package metrics counts what the server does and writes it in the Prometheus text
// format, which Grafana, CloudWatch and Azure Monitor all read, with no client library.
package metrics

import (
	"fmt"
	"io"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// Registry holds every metric. Writes are lock-free once a series exists; the
// mutex only guards creating a new label combination.
type Registry struct {
	mu     sync.Mutex
	order  []string
	help   map[string]string
	kind   map[string]string
	series map[string]map[string]*series
	gauges map[string]func() float64
	edges  map[string][]float64
}

type series struct {
	labels string
	value  atomic.Uint64 // float64 bits, for counters
	hist   *histogram
}

func New() *Registry {
	return &Registry{
		help: map[string]string{}, kind: map[string]string{},
		series: map[string]map[string]*series{}, gauges: map[string]func() float64{},
		edges: map[string][]float64{},
	}
}

func (r *Registry) declare(name, kind, help string) {
	if _, ok := r.kind[name]; ok {
		return
	}
	r.order = append(r.order, name)
	r.kind[name], r.help[name] = kind, help
	r.series[name] = map[string]*series{}
}

func (r *Registry) find(name string, labels []string, make func() *series) *series {
	key := labelString(labels)

	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.series[name][key]
	if !ok {
		s = make()
		s.labels = key
		r.series[name][key] = s
	}
	return s
}

type Counter struct {
	r    *Registry
	name string
}

func (r *Registry) Counter(name, help string) Counter {
	r.mu.Lock()
	r.declare(name, "counter", help)
	r.mu.Unlock()
	return Counter{r, name}
}

// Add takes label pairs: Add(1, "route", "GET /api/x", "code", "200").
func (c Counter) Add(n float64, labels ...string) {
	s := c.r.find(c.name, labels, func() *series { return &series{} })
	for {
		old := s.value.Load()
		next := math.Float64bits(math.Float64frombits(old) + n)
		if s.value.CompareAndSwap(old, next) {
			return
		}
	}
}

// Gauge is read when scraped, so it is always current and costs nothing between.
func (r *Registry) Gauge(name, help string, read func() float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.declare(name, "gauge", help)
	r.gauges[name] = read
}

type Histogram struct {
	r       *Registry
	name    string
	buckets []float64
}

type histogram struct {
	counts []atomic.Uint64 // one per bucket, plus +Inf
	sum    atomic.Uint64
}

// Latency buckets in seconds, finer at the fast end where most requests land.
var LatencyBuckets = []float64{0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5}

func (r *Registry) Histogram(name, help string, buckets []float64) Histogram {
	r.mu.Lock()
	r.declare(name, "histogram", help)
	r.edges[name] = slices.Clone(buckets)
	r.mu.Unlock()
	return Histogram{r, name, slices.Clone(buckets)}
}

func (h Histogram) Observe(v float64, labels ...string) {
	s := h.r.find(h.name, labels, func() *series {
		return &series{hist: &histogram{counts: make([]atomic.Uint64, len(h.buckets)+1)}}
	})
	i := sort.SearchFloat64s(h.buckets, v)
	s.hist.counts[i].Add(1)
	for {
		old := s.hist.sum.Load()
		if s.hist.sum.CompareAndSwap(old, math.Float64bits(math.Float64frombits(old)+v)) {
			return
		}
	}
}

// Write puts out every metric in the Prometheus text exposition format.
func (r *Registry) Write(w io.Writer) error {
	r.mu.Lock()
	names := slices.Clone(r.order)
	r.mu.Unlock()

	for _, name := range names {
		r.mu.Lock()
		kind, help, read, edges := r.kind[name], r.help[name], r.gauges[name], r.edges[name]
		list := make([]*series, 0, len(r.series[name]))
		for _, s := range r.series[name] {
			list = append(list, s)
		}
		r.mu.Unlock()
		slices.SortFunc(list, func(a, b *series) int { return strings.Compare(a.labels, b.labels) })

		if _, err := fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n", name, help, name, kind); err != nil {
			return err
		}

		switch kind {
		case "gauge":
			fmt.Fprintf(w, "%s %s\n", name, num(read()))
		case "counter":
			for _, s := range list {
				fmt.Fprintf(w, "%s%s %s\n", name, braces(s.labels), num(math.Float64frombits(s.value.Load())))
			}
		case "histogram":
			for _, s := range list {
				var running uint64
				for i, edge := range edges {
					running += s.hist.counts[i].Load()
					fmt.Fprintf(w, "%s_bucket%s %d\n", name, braces(join(s.labels, `le="`+num(edge)+`"`)), running)
				}
				running += s.hist.counts[len(edges)].Load()
				fmt.Fprintf(w, "%s_bucket%s %d\n", name, braces(join(s.labels, `le="+Inf"`)), running)
				fmt.Fprintf(w, "%s_sum%s %s\n", name, braces(s.labels), num(math.Float64frombits(s.hist.sum.Load())))
				fmt.Fprintf(w, "%s_count%s %d\n", name, braces(s.labels), running)
			}
		}
	}
	return nil
}

func labelString(pairs []string) string {
	var b strings.Builder
	for i := 0; i+1 < len(pairs); i += 2 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(pairs[i])
		b.WriteString(`="`)
		b.WriteString(escape(pairs[i+1]))
		b.WriteByte('"')
	}
	return b.String()
}

// A route or a label value could carry a quote or a newline; the format says how
// to escape both, and an unescaped one would break every line after it.
func escape(v string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(v)
}

func braces(labels string) string {
	if labels == "" {
		return ""
	}
	return "{" + labels + "}"
}

func join(a, b string) string {
	if a == "" {
		return b
	}
	return a + "," + b
}

func num(v float64) string {
	return strconv.FormatFloat(v, 'g', -1, 64)
}
