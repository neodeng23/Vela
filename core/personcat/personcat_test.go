package personcat

import "testing"

func TestCategories(t *testing.T) {
	if got := FromCountries([]string{"HK"}); got != Domestic {
		t.Fatalf("HK = %q", got)
	}
	if got := FromCountries([]string{"US", "GB"}); got != Western {
		t.Fatalf("US = %q", got)
	}
	if got := FromCountries([]string{"KR"}); got != Other {
		t.Fatalf("KR = %q", got)
	}
	if got := FromProductionCountriesJSON(`["JP"]`); got != Other {
		t.Fatalf("JP json = %q", got)
	}
	if got := ForScrapeKind("jav_western"); got != WesternAdult {
		t.Fatalf("western = %q", got)
	}
	if got := ForScrapeKind("jav_censored"); got != JapaneseAdult {
		t.Fatalf("censored = %q", got)
	}
}
