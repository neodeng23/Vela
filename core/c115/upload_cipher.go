package c115

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"hash/crc32"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// Upload protocol crypto for 115's uplb initupload endpoint (used by the
// rapid-upload / "秒传" path). Independent from the downurl RSA codec.

var (
	uploadAESKey    = mustHexBytes("fb1a19d652f5aaf7bc651d0f69bf422f")
	uploadAESIV     = mustHexBytes("69bf422f49960550a0ad44ec3446cb4c")
	uploadAESPubKey = mustHexBytes("1d030e80a178dceececda377de128d8ed9ddcf55ae61ed46ea121a1cfc81")
	uploadCRCSalt   = []byte("^j>WD3Kr?J2gLFjD4W2y@")
	uploadMD5Salt   = []byte("Qclm8MGWUv59TnrR0XPg")
)

func mustHexBytes(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic("c115: invalid hex constant")
	}
	return b
}

func uploadAESEncrypt(data []byte) []byte {
	padSize := aes.BlockSize - len(data)%aes.BlockSize
	padded := make([]byte, 0, len(data)+padSize)
	padded = append(padded, data...)
	padded = append(padded, bytes.Repeat([]byte{byte(padSize)}, padSize)...)
	block, err := aes.NewCipher(uploadAESKey)
	if err != nil {
		panic(err)
	}
	out := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, uploadAESIV).CryptBlocks(out, padded)
	return out
}

func uploadAESDecrypt(data []byte) ([]byte, error) {
	data = data[:len(data)&^0x0F]
	if len(data) == 0 {
		return nil, newError(KindCipher, "115 upload response has no complete AES block")
	}
	block, err := aes.NewCipher(uploadAESKey)
	if err != nil {
		return nil, newError(KindCipher, "115 upload AES init failed")
	}
	out := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, uploadAESIV).CryptBlocks(out, data)
	return uploadUnpad(out), nil
}

func uploadUnpad(data []byte) []byte {
	if len(data) == 0 {
		return data
	}
	size := int(data[len(data)-1])
	if size > 0 && size <= aes.BlockSize {
		tail := data[len(data)-size:]
		ok := true
		for _, b := range tail {
			if int(b) != size {
				ok = false
				break
			}
		}
		if ok {
			return data[:len(data)-size]
		}
	}
	return data
}

func uploadLZ4BlockDecompress(data []byte) ([]byte, error) {
	var out []byte
	cursor := 0
	for cursor < len(data) {
		token := data[cursor]
		cursor++
		litLen := int(token >> 4)
		if litLen == 15 {
			for cursor < len(data) && data[cursor] == 255 {
				litLen += 255
				cursor++
			}
			if cursor >= len(data) {
				return nil, newError(KindCipher, "invalid 115 upload LZ4 literal length")
			}
			litLen += int(data[cursor])
			cursor++
		}
		end := cursor + litLen
		if end > len(data) {
			return nil, newError(KindCipher, "truncated 115 upload LZ4 literals")
		}
		out = append(out, data[cursor:end]...)
		cursor = end
		if cursor >= len(data) {
			break
		}
		if cursor+2 > len(data) {
			return nil, newError(KindCipher, "invalid 115 upload LZ4 match offset")
		}
		matchOff := int(data[cursor]) | int(data[cursor+1])<<8
		cursor += 2
		if matchOff <= 0 || matchOff > len(out) {
			return nil, newError(KindCipher, "invalid 115 upload LZ4 match offset")
		}
		matchLen := int(token & 0x0F)
		if matchLen == 15 {
			for cursor < len(data) && data[cursor] == 255 {
				matchLen += 255
				cursor++
			}
			if cursor >= len(data) {
				return nil, newError(KindCipher, "invalid 115 upload LZ4 match length")
			}
			matchLen += int(data[cursor])
			cursor++
		}
		matchLen += 4
		for i := 0; i < matchLen; i++ {
			out = append(out, out[len(out)-matchOff])
		}
	}
	return out, nil
}

func uploadLZ4Decompress(data []byte) ([]byte, error) {
	var out []byte
	cursor := 0
	for cursor+2 < len(data) {
		clen := int(data[cursor]) | int(data[cursor+1])<<8
		cursor += 2
		if clen == 0 {
			break
		}
		end := cursor + clen
		if end > len(data) {
			return nil, newError(KindCipher, "truncated 115 upload LZ4 frame")
		}
		block, err := uploadLZ4BlockDecompress(data[cursor:end])
		if err != nil {
			return nil, err
		}
		out = append(out, block...)
		cursor = end
	}
	return out, nil
}

func ecdhEncodeUploadToken(timestamp int64) string {
	token := make([]byte, 0, 64)
	token = append(token, uploadAESPubKey[:15]...)
	token = append(token, 0x00, 's', 0x00, 0x00, 0x00)
	var ts [4]byte
	binary.LittleEndian.PutUint32(ts[:], uint32(timestamp))
	token = append(token, ts[:]...)
	token = append(token, uploadAESPubKey[15:]...)
	token = append(token, 0x00, 0x01, 0x00, 0x00, 0x00)
	sum := crc32.ChecksumIEEE(append(append([]byte{}, uploadCRCSalt...), token...))
	var crcBuf [4]byte
	binary.LittleEndian.PutUint32(crcBuf[:], sum)
	token = append(token, crcBuf[:]...)
	return base64.StdEncoding.EncodeToString(token)
}

// makeUploadPayload builds the k_ec param and AES-CBC encrypted body for the
// initupload endpoint. timestamp is explicit so tests are deterministic.
func makeUploadPayload(payload map[string]string, timestamp int64) (url.Values, []byte) {
	p := make(map[string]string, len(payload)+3)
	for k, v := range payload {
		p[k] = v
	}
	p["t"] = strconv.FormatInt(timestamp, 10)

	sig := sha1.New()
	sig.Write([]byte(p["userkey"]))
	inner := sha1.Sum([]byte(p["userid"] + p["fileid"] + p["target"] + "0"))
	sig.Write([]byte(hex.EncodeToString(inner[:])))
	sig.Write([]byte("000000"))
	p["sig"] = strings.ToUpper(hex.EncodeToString(sig.Sum(nil)))

	tok := md5.New()
	tok.Write(uploadMD5Salt)
	tok.Write([]byte(p["fileid"] + p["filesize"] + p["sign_key"] + p["sign_val"] + p["userid"] + p["t"]))
	uidSum := md5.Sum([]byte(p["userid"]))
	tok.Write([]byte(hex.EncodeToString(uidSum[:])))
	tok.Write([]byte(p["appversion"]))
	p["token"] = hex.EncodeToString(tok.Sum(nil))

	keys := make([]string, 0, len(p))
	for k, v := range p {
		if v != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(p[k]))
	}
	body := []byte(strings.Join(parts, "&"))

	return url.Values{"k_ec": {ecdhEncodeUploadToken(timestamp)}}, uploadAESEncrypt(body)
}

func decryptUploadResponse(content []byte) (map[string]any, error) {
	plain, err := uploadAESDecrypt(content)
	if err != nil {
		return nil, err
	}
	raw, err := uploadLZ4Decompress(plain)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out map[string]any
	if err := dec.Decode(&out); err != nil {
		return nil, newError(KindCipher, "115 upload response is not valid JSON")
	}
	return out, nil
}
