package c115

import (
	"encoding/hex"
	"strings"
	"testing"
)

func TestUploadAESEncryptReference(t *testing.T) {
	got := uploadAESEncrypt([]byte(`{"status":2,"pick_code":"XYZ"}`))
	want := "c1879693ca47bba8c516a3a284fd5ca850d168110053dfd176aee27c0626999a"
	if hex.EncodeToString(got) != want {
		t.Fatalf("uploadAESEncrypt = %x", got)
	}
	plain, err := uploadAESDecrypt(got)
	if err != nil {
		t.Fatalf("uploadAESDecrypt: %v", err)
	}
	if string(plain) != `{"status":2,"pick_code":"XYZ"}` {
		t.Fatalf("uploadAESDecrypt = %q", plain)
	}
}

func TestECDHUploadTokenReference(t *testing.T) {
	got := ecdhEncodeUploadToken(1700000000)
	want := "HQMOgKF43O7OzaN33hKNAHMAAAAA8VNljtndz1WuYe1G6hIaHPyBAAEAAACWHoRq"
	if got != want {
		t.Fatalf("ecdhEncodeUploadToken = %s", got)
	}
}

func TestMakeUploadPayloadReference(t *testing.T) {
	payload := map[string]string{
		"appversion": "11.0.0.0",
		"fileid":     strings.Repeat("A", 40),
		"filename":   "x y.mp4",
		"filesize":   "123",
		"target":     "U_1_123",
		"sign_key":   "",
		"sign_val":   "",
		"topupload":  "true",
		"userid":     "111",
		"userkey":    "abc",
	}
	params, body := makeUploadPayload(payload, 1700000000)
	if params.Get("k_ec") != "HQMOgKF43O7OzaN33hKNAHMAAAAA8VNljtndz1WuYe1G6hIaHPyBAAEAAACWHoRq" {
		t.Fatalf("k_ec = %s", params.Get("k_ec"))
	}
	plain, err := uploadAESDecrypt(body)
	if err != nil {
		t.Fatalf("uploadAESDecrypt: %v", err)
	}
	want := "appversion=11.0.0.0&fileid=" + strings.Repeat("A", 40) +
		"&filename=x+y.mp4&filesize=123&sig=9D6F20F84D949B697900AB76A9BA9B821644DC19&t=1700000000" +
		"&target=U_1_123&token=bd0a0648bcac99a610f45b89e2d6d6f1&topupload=true&userid=111&userkey=abc"
	if string(plain) != want {
		t.Fatalf("payload body mismatch:\n got %s\nwant %s", plain, want)
	}
}

func TestUploadLZ4Decompress(t *testing.T) {
	if out, err := uploadLZ4Decompress([]byte{}); err != nil || len(out) != 0 {
		t.Fatalf("empty frame: %v %q", err, out)
	}
	hello := []byte{0x0c, 0x00, 0xb0, 'h', 'e', 'l', 'l', 'o', ' ', 'w', 'o', 'r', 'l', 'd'}
	if out, err := uploadLZ4Decompress(hello); err != nil || string(out) != "hello world" {
		t.Fatalf("literal frame: %v %q", err, out)
	}
	// literal "abc" + match copy 6 bytes from offset 3 -> "abcabcabc"
	repeat := []byte{0x06, 0x00, 0x32, 'a', 'b', 'c', 0x03, 0x00}
	if out, err := uploadLZ4Decompress(repeat); err != nil || string(out) != "abcabcabc" {
		t.Fatalf("match frame: %v %q", err, out)
	}
	if _, err := uploadLZ4Decompress([]byte{0x05, 0x00, 0x10, 'a', 'b'}); !IsKind(err, KindCipher) {
		t.Fatalf("truncated frame should fail with cipher error, got %v", err)
	}
}
