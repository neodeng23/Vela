package scrape

import "testing"

func TestCloudflareChallengeDetection(t *testing.T) {
	cases := []struct {
		name string
		html string
		want bool
	}{
		{"avbase real page carries a challenge-platform script",
			`<html><head><title>水原みその | AV検索データベース</title></head><body><script src="/cdn-cgi/challenge-platform/scripts/jsd/main.js"></script></body></html>`, false},
		{"english interstitial",
			`<html><head><title>Just a moment...</title></head><body></body></html>`, true},
		{"chinese interstitial",
			`<html><head><title>请稍候…</title></head><body>正在进行安全验证</body></html>`, true},
		{"text-only interstitial",
			`<html><body>本网站使用安全服务防护恶意自动程序。正在进行安全验证</body></html>`, true},
		{"plain page", `<html><head><title>Hello</title></head><body>ok</body></html>`, false},
	}
	for _, c := range cases {
		if got := cloudflareChallengeHTML(c.html); got != c.want {
			t.Errorf("%s: cloudflareChallengeHTML = %v, want %v", c.name, got, c.want)
		}
	}
	if !isChallengeTitle("请稍候…") || isChallengeTitle("三上悠亜 | AV検索データベース") {
		t.Fatal("isChallengeTitle wrong")
	}
}
