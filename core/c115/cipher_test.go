package c115

import (
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

func TestXORBytesReference(t *testing.T) {
	got := xorBytes([]byte("abcdefghijklmnop"), []byte{1, 2, 3, 4})
	if hex.EncodeToString(got) != "606060606464646c686868686c6c6c74" {
		t.Fatalf("xorBytes = %x", got)
	}
}

func TestDeriveKeyReference(t *testing.T) {
	rand := make([]byte, 16)
	for i := range rand {
		rand[i] = byte(i)
	}
	got := deriveKey(rand, 12)
	if hex.EncodeToString(got) != "ac81271bc54352d81c587497" {
		t.Fatalf("deriveKey = %x", got)
	}
}

func TestRSAEncodeReference(t *testing.T) {
	got, err := encryptDownURLPayload(map[string]any{"pickcode": "abc123", "user_id": "111"})
	if err != nil {
		t.Fatalf("encryptDownURLPayload: %v", err)
	}
	want := "LAuXrlA+B3Y20Yn45Mv8VpbigdHwKxMhxlCxqBgSn2gPRicpwjXgfiCTQAtkLPt6OOGW3qEfezoCAg8S/8fM+1DxKYzwbGDwEQViS1DlLWTaH0jbtPHLc4yHeaJ5d8313iqHbljzHBeZ2WXzQxuyOYp3JpQK3L7CZhkIhjn9t/I="
	if got != want {
		t.Fatalf("encryptDownURLPayload mismatch:\n got %s\nwant %s", got, want)
	}
}

func TestDecryptDownURLPayloadFixture(t *testing.T) {
	raw, err := os.ReadFile("testdata/downurl_response.txt")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	payload, err := decryptDownURLPayload(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("decryptDownURLPayload: %v", err)
	}
	if len(payload) != 1 {
		t.Fatalf("payload has %d entries", len(payload))
	}
	for _, v := range payload {
		entry, ok := v.(map[string]any)
		if !ok {
			t.Fatal("entry is not an object")
		}
		if asInt64(entry["file_size"]) != 1522452804 {
			t.Fatalf("file_size = %v", entry["file_size"])
		}
		urlObj, ok := entry["url"].(map[string]any)
		if !ok {
			t.Fatal("url object missing")
		}
		link := asString(urlObj["url"])
		if !strings.HasPrefix(link, "http") || !strings.Contains(link, "t=") {
			t.Fatalf("unexpected url: %q", link)
		}
		if asString(entry["file_name"]) == "" || asString(entry["sha1"]) == "" || asString(entry["pick_code"]) == "" {
			t.Fatal("fixture entry is missing expected fields")
		}
	}
}

func TestDecryptDownURLPayloadRejectsGarbage(t *testing.T) {
	if _, err := decryptDownURLPayload("not-base64!!"); !IsKind(err, KindCipher) {
		t.Fatalf("want cipher error, got %v", err)
	}
	if _, err := decryptDownURLPayload("QUJDRA=="); !IsKind(err, KindCipher) {
		t.Fatalf("want cipher error for short block, got %v", err)
	}
}
