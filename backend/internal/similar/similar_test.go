package similar

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

const essay = "Refraction happens because light travels at different speeds in different materials, so when a ray crosses from air into glass it slows down and its direction changes toward the normal line."

func ids(pairs []Pair) []string {
	var out []string
	for _, p := range pairs {
		out = append(out, p.A+"-"+p.B)
	}
	return out
}

func TestACopyIsFoundAndAnHonestAnswerIsNot(t *testing.T) {
	docs := []Doc{
		{"aarav", essay},
		{"mira", strings.Replace(essay, "different materials", "various materials", 1) + " This is my own work."},
		{"kabir", "When light moves between two media of different optical density, its speed changes, which bends the ray. A pencil in water looks broken for this reason."},
	}

	got := Find(docs, nil, Defaults)
	if len(got) != 1 || got[0].A != "aarav" || got[0].B != "mira" {
		t.Fatalf("pairs = %v", ids(got))
	}
	if got[0].Score < 0.8 || !strings.Contains(got[0].Shared, "it slows down and its direction changes") {
		t.Errorf("pair = %+v", got[0])
	}
}

func TestQuotingTheQuestionIsNotCopying(t *testing.T) {
	prompt := "Explain why a ray of light bends when it passes from air into glass at an angle to the surface"
	docs := []Doc{
		{"a", prompt + " because it is faster in air."},
		{"b", prompt + " since glass is denser than air."},
	}
	if got := Find(docs, []string{prompt}, Defaults); len(got) != 0 {
		t.Errorf("flagged %v for quoting the question", ids(got))
	}
}

func TestPhrasingTheWholeClassUsesIsIgnored(t *testing.T) {
	lesson := "the angle of incidence equals the angle of reflection for a plane mirror"
	var docs []Doc
	for i, extra := range []string{"which we saw with the torch", "as shown in my diagram above", "and I measured thirty degrees", "so the image looks reversed", "like the periscope we built"} {
		docs = append(docs, Doc{fmt.Sprint("s", i), lesson + " " + extra})
	}
	if got := Find(docs, nil, Defaults); len(got) != 0 {
		t.Errorf("flagged %v for repeating the lesson", ids(got))
	}
}

func TestShortAnswersAreLeftAlone(t *testing.T) {
	docs := []Doc{{"a", "Photosynthesis in green plants"}, {"b", "Photosynthesis in green plants"}}
	if got := Find(docs, nil, Defaults); len(got) != 0 {
		t.Errorf("flagged short answers: %v", ids(got))
	}
}

func TestIndianScriptsSplitIntoWords(t *testing.T) {
	w := words("प्रकाश का अपवर्तन, కాంతి వక్రీభవనం!")
	if len(w) != 5 || w[0] != "प्रकाश" || w[4] != "వక్రీభవనం" {
		t.Errorf("words = %q", w)
	}
}

// With hundreds of answers the MinHash path takes over. It should still find
// the planted copies; it is allowed to compare far fewer pairs to do it.
func TestMinHashFindsWhatExactComparisonFinds(t *testing.T) {
	vocab := strings.Fields("light ray glass water mirror lens angle normal speed medium dense bends travels surface prism colour wave image focus beam")
	rng := rand.New(rand.NewPCG(1, 2))
	var docs []Doc
	for i := range 600 {
		var b strings.Builder
		for range 40 {
			b.WriteString(vocab[rng.IntN(len(vocab))] + " ")
		}
		docs = append(docs, Doc{fmt.Sprintf("d%03d", i), b.String()})
	}
	docs[10].Text, docs[400].Text = essay, essay+" I agree."
	docs[20].Text, docs[555].Text = essay+" twice", strings.Replace(essay, "glass", "water", 1)

	exact := Find(docs, nil, Options{Words: 4, MinWords: 12, Threshold: 0.6, Common: 0.5, Exact: 1000})
	fast := Find(docs, nil, Defaults)

	if len(exact) == 0 {
		t.Fatal("exact comparison found nothing")
	}
	for _, want := range ids(exact) {
		found := false
		for _, got := range ids(fast) {
			found = found || got == want
		}
		if !found {
			t.Errorf("MinHash missed %s", want)
		}
	}
}

func corpus(n int) []Doc {
	vocab := strings.Fields("light ray glass water mirror lens angle normal speed medium dense bends travels surface prism colour wave image focus beam")
	rng := rand.New(rand.NewPCG(3, 4))
	docs := make([]Doc, n)
	for i := range docs {
		var b strings.Builder
		for range 60 {
			b.WriteString(vocab[rng.IntN(len(vocab))] + " ")
		}
		docs[i] = Doc{fmt.Sprint(i), b.String()}
	}
	return docs
}

func BenchmarkEveryPair(b *testing.B) {
	docs := corpus(2000)
	opt := Defaults
	opt.Exact = 1 << 30
	for b.Loop() {
		Find(docs, nil, opt)
	}
}

func BenchmarkMinHash(b *testing.B) {
	docs := corpus(2000)
	for b.Loop() {
		Find(docs, nil, Defaults)
	}
}
