// Package similar finds written answers too alike to be independent: each becomes a
// set of overlapping word runs, scored by how much of the shorter one the other holds.
package similar

import (
	"hash/fnv"
	"slices"
	"strings"
	"unicode"
)

type Doc struct {
	ID   string
	Text string
}

type Pair struct {
	A, B    string
	Score   float64 // share of the shorter answer found in the other, 0 to 1
	Jaccard float64
	Shared  string // the longest run of words they have in common
}

type Options struct {
	Words     int     // words per shingle
	MinWords  int     // shorter answers are skipped: "photosynthesis" matching is not copying
	Threshold float64 // pairs scoring at least this are reported
	Common    float64 // a shingle in more than this share of answers is ordinary phrasing
	Exact     int     // up to this many answers, compare every pair; above it, use MinHash
}

var Defaults = Options{Words: 4, MinWords: 12, Threshold: 0.6, Common: 0.5, Exact: 300}

type prepared struct {
	id    string
	words []string
	set   map[uint64]struct{}
}

// Find reports suspicious pairs, most alike first. ignore is text every student
// was given, like the question itself, so quoting it doesn't count.
func Find(docs []Doc, ignore []string, opt Options) []Pair {
	given := map[uint64]struct{}{}
	for _, t := range ignore {
		for h := range shingles(words(t), opt.Words) {
			given[h] = struct{}{}
		}
	}

	var ready []prepared
	for _, d := range docs {
		w := words(d.Text)
		if len(w) < opt.MinWords {
			continue
		}
		set := shingles(w, opt.Words)
		for h := range given {
			delete(set, h)
		}
		ready = append(ready, prepared{id: d.ID, words: w, set: set})
	}

	dropCommon(ready, opt.Common)

	var candidates [][2]int
	if len(ready) <= opt.Exact {
		for i := range ready {
			for j := i + 1; j < len(ready); j++ {
				candidates = append(candidates, [2]int{i, j})
			}
		}
	} else {
		candidates = lshCandidates(ready)
	}

	var out []Pair
	for _, c := range candidates {
		a, b := ready[c[0]], ready[c[1]]
		if len(a.set) < 3 || len(b.set) < 3 {
			continue
		}
		both := 0
		for h := range a.set {
			if _, ok := b.set[h]; ok {
				both++
			}
		}
		score := float64(both) / float64(min(len(a.set), len(b.set)))
		if score < opt.Threshold {
			continue
		}
		out = append(out, Pair{
			A: a.id, B: b.id, Score: score,
			Jaccard: float64(both) / float64(len(a.set)+len(b.set)-both),
			Shared:  longestRun(a.words, b.words),
		})
	}

	slices.SortFunc(out, func(x, y Pair) int {
		switch {
		case x.Score > y.Score:
			return -1
		case x.Score < y.Score:
			return 1
		}
		return strings.Compare(x.A+x.B, y.A+y.B)
	})
	return out
}

// dropCommon removes phrasing most of the class used. When half the batch writes
// "light bends when it passes", that is the lesson working, not copying.
func dropCommon(docs []prepared, share float64) {
	if len(docs) < 4 {
		return
	}
	seen := map[uint64]int{}
	for _, d := range docs {
		for h := range d.set {
			seen[h]++
		}
	}
	limit := int(share * float64(len(docs)))
	for _, d := range docs {
		for h := range d.set {
			if seen[h] > limit {
				delete(d.set, h)
			}
		}
	}
}

// words lowercases and keeps letters, digits and combining marks, so Hindi and
// Telugu answers split into real words instead of losing their vowel signs.
func words(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	})
}

func shingles(w []string, k int) map[uint64]struct{} {
	set := map[uint64]struct{}{}
	if len(w) < k {
		k = len(w)
	}
	for i := 0; i+k <= len(w); i++ {
		h := fnv.New64a()
		for _, word := range w[i : i+k] {
			h.Write([]byte(word))
			h.Write([]byte{0})
		}
		set[h.Sum64()] = struct{}{}
	}
	return set
}

const (
	perms = 128
	bands = 32
	rows  = perms / bands
)

// lshCandidates is MinHash with 32 bands of 4: pairs with Jaccard around 0.5 or more
// almost always share a bucket, and most others are never compared at all.
func lshCandidates(docs []prepared) [][2]int {
	sigs := make([][perms]uint64, len(docs))
	for i, d := range docs {
		for p := range perms {
			sigs[i][p] = ^uint64(0)
		}
		for h := range d.set {
			for p := range perms {
				if v := mix(h ^ seeds[p]); v < sigs[i][p] {
					sigs[i][p] = v
				}
			}
		}
	}

	seen := map[[2]int]bool{}
	var out [][2]int
	for b := range bands {
		buckets := map[uint64][]int{}
		for i := range docs {
			key := uint64(b)
			for r := range rows {
				key = mix(key ^ sigs[i][b*rows+r])
			}
			buckets[key] = append(buckets[key], i)
		}
		for _, group := range buckets {
			for x := 0; x < len(group); x++ {
				for y := x + 1; y < len(group); y++ {
					pair := [2]int{group[x], group[y]}
					if !seen[pair] {
						seen[pair] = true
						out = append(out, pair)
					}
				}
			}
		}
	}
	return out
}

var seeds = func() [perms]uint64 {
	var s [perms]uint64
	x := uint64(0x9E3779B97F4A7C15)
	for i := range s {
		x = mix(x + uint64(i))
		s[i] = x
	}
	return s
}()

// mix is the splitmix64 finaliser: cheap, and good enough to act as a family of
// independent hash functions when xored with a different seed each time.
func mix(x uint64) uint64 {
	x ^= x >> 30
	x *= 0xBF58476D1CE4E5B9
	x ^= x >> 27
	x *= 0x94D049BB133111EB
	return x ^ x>>31
}

// longestRun is the longest stretch of words both answers share, which is what a
// tutor wants to see to judge a flag in two seconds.
func longestRun(a, b []string) string {
	a, b = a[:min(len(a), 400)], b[:min(len(b), 400)]
	best, end := 0, 0
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for i := 1; i <= len(a); i++ {
		for j := 1; j <= len(b); j++ {
			if a[i-1] == b[j-1] {
				cur[j] = prev[j-1] + 1
				if cur[j] > best {
					best, end = cur[j], i
				}
			} else {
				cur[j] = 0
			}
		}
		prev, cur = cur, prev
	}
	return strings.Join(a[end-best:end], " ")
}
