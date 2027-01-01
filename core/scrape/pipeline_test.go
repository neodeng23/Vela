package scrape

import "testing"

// A movie/series candidate must not bind when neither the title nor the
// year agrees: before the gate the first TMDB hit (relevance +1) bound
// itself even with a 2+ year gap.
func TestPickCandidateRejectsWeakMatch(t *testing.T) {
	q := Query{Title: "真爱如血", Year: 2008}
	cands := []Candidate{
		{Title: "完全不同的片子", Year: 2011},
		{Title: "真爱如血", Year: 2008},
	}
	got, ok := pickCandidate(KindMovie, q, cands)
	if !ok || got.Title != "真爱如血" || got.Year != 2008 {
		t.Fatalf("expected the exact match, got %+v ok=%v", got, ok)
	}
	// Only a weak candidate → refuse rather than bind the wrong work.
	_, ok = pickCandidate(KindMovie, q, cands[:1])
	if ok {
		t.Fatal("weak candidate (title and year both off) must be rejected")
	}
	// Same title, year off by one: title match is enough.
	_, ok = pickCandidate(KindMovie, q, []Candidate{{Title: "真爱如血", Year: 2009}})
	if !ok {
		t.Fatal("title match alone must be accepted")
	}
	// Different title, exact year: year match is enough.
	_, ok = pickCandidate(KindMovie, q, []Candidate{{Title: "True Blood", Year: 2008}})
	if !ok {
		t.Fatal("exact year match alone must be accepted")
	}
	// No year on the query side: only the title can carry it.
	_, ok = pickCandidate(KindMovie, Query{Title: "真爱如血"}, []Candidate{{Title: "别的", Year: 2008}})
	if ok {
		t.Fatal("without a query year a title mismatch must be rejected")
	}
}
