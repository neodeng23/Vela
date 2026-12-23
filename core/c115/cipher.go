package c115

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"strings"
)

// This file ports the RSA/XOR codec used by 115's chrome downurl endpoint.
// It is a faithful port of the algorithm observed in the wild; the
// "encrypt" and "decrypt" operations both use the public exponent.

const (
	rsaBlockSize   = 128
	rsaMessageSize = 117
)

var (
	rsaN   = mustHexBig("8686980C0F5A24C4B9D43020CD2C22703FF3F450756529058B1CF88F09B8602136477198A6E2683149659BD122C33592FDB5AD47944AD1EA4D36C6B172AAD6338C3BB6AC6227502D010993AC967D1AEF00F0C8E038DE2E4D3BC2EC368AF2E9F10A6F1EDA4F7262F136420C07C331B871BF139F74F3010E3C4FE57DF3AFB71683")
	rsaE   = big.NewInt(0x10001)
	rsaKey = []byte{0x8d, 0xa5, 0xa5, 0x8d}
	gKeyL  = []byte{0x78, 0x06, 0xad, 0x4c, 0x33, 0x86, 0x5d, 0x18, 0x4c, 0x01, 0x3f, 0x46}
	gKTS   = []byte{
		0xf0, 0xe5, 0x69, 0xae, 0xbf, 0xdc, 0xbf, 0x8a, 0x1a, 0x45, 0xe8, 0xbe, 0x7d, 0xa6, 0x73, 0xb8,
		0xde, 0x8f, 0xe7, 0xc4, 0x45, 0xda, 0x86, 0xc4, 0x9b, 0x64, 0x8b, 0x14, 0x6a, 0xb4, 0xf1, 0xaa,
		0x38, 0x01, 0x35, 0x9e, 0x26, 0x69, 0x2c, 0x86, 0x00, 0x6b, 0x4f, 0xa5, 0x36, 0x34, 0x62, 0xa6,
		0x2a, 0x96, 0x68, 0x18, 0xf2, 0x4a, 0xfd, 0xbd, 0x6b, 0x97, 0x8f, 0x4d, 0x8f, 0x89, 0x13, 0xb7,
		0x6c, 0x8e, 0x93, 0xed, 0x0e, 0x0d, 0x48, 0x3e, 0xd7, 0x2f, 0x88, 0xd8, 0xfe, 0xfe, 0x7e, 0x86,
		0x50, 0x95, 0x4f, 0xd1, 0xeb, 0x83, 0x26, 0x34, 0xdb, 0x66, 0x7b, 0x9c, 0x7e, 0x9d, 0x7a, 0x81,
		0x32, 0xea, 0xb6, 0x33, 0xde, 0x3a, 0xa9, 0x59, 0x34, 0x66, 0x3b, 0xaa, 0xba, 0x81, 0x60, 0x48,
		0xb9, 0xd5, 0x81, 0x9c, 0xf8, 0x6c, 0x84, 0x77, 0xff, 0x54, 0x78, 0x26, 0x5f, 0xbe, 0xe8, 0x1e,
		0x36, 0x9f, 0x34, 0x80, 0x5c, 0x45, 0x2c, 0x9b, 0x76, 0xd5, 0x1b, 0x8f, 0xcc, 0xc3, 0xb8, 0xf5,
	}
)

func mustHexBig(h string) *big.Int {
	v, ok := new(big.Int).SetString(h, 16)
	if !ok {
		panic("c115: invalid RSA constant")
	}
	return v
}

func xorBytes(data, key []byte) []byte {
	out := make([]byte, 0, len(data))
	remainder := len(data) & 3
	for i := 0; i < remainder; i++ {
		out = append(out, data[i]^key[i])
	}
	offset := remainder
	for offset < len(data) {
		n := len(key)
		if len(data)-offset < n {
			n = len(data) - offset
		}
		for i := 0; i < n; i++ {
			out = append(out, data[offset+i]^key[i])
		}
		offset += len(key)
	}
	return out
}

func deriveKey(randKey []byte, length int) []byte {
	result := make([]byte, length)
	offset := length * (length - 1)
	for i := 0; i < length; i++ {
		result[i] = gKTS[offset] ^ byte((int(randKey[i])+int(gKTS[i*length]))&0xFF)
		offset -= length
	}
	return result
}

func reverseBytes(b []byte) {
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
}

func leftPad(b []byte, size int) []byte {
	if len(b) >= size {
		return b
	}
	out := make([]byte, size)
	copy(out[size-len(b):], b)
	return out
}

// rsaEncode implements the downurl request payload encoding.
func rsaEncode(data []byte) string {
	x := xorBytes(data, rsaKey)
	reverseBytes(x)
	payload := make([]byte, 0, 16+len(x))
	payload = append(payload, make([]byte, 16)...)
	payload = append(payload, xorBytes(x, gKeyL)...)

	var out []byte
	for off := 0; off < len(payload); off += rsaMessageSize {
		end := off + rsaMessageSize
		if end > len(payload) {
			end = len(payload)
		}
		chunk := payload[off:end]
		padded := make([]byte, 0, rsaBlockSize)
		padded = append(padded, 0)
		padded = append(padded, bytes.Repeat([]byte{2}, 126-len(chunk))...)
		padded = append(padded, 0)
		padded = append(padded, chunk...)
		m := new(big.Int).SetBytes(padded)
		c := new(big.Int).Exp(m, rsaE, rsaN)
		out = append(out, leftPad(c.Bytes(), rsaBlockSize)...)
	}
	return base64.StdEncoding.EncodeToString(out)
}

// rsaDecode decodes a downurl response payload.
func rsaDecode(encoded string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return nil, newError(KindCipher, "115 downurl response is not base64")
	}
	if len(raw) == 0 || len(raw)%rsaBlockSize != 0 {
		return nil, newError(KindCipher, "115 downurl response has an invalid RSA block size")
	}
	var output []byte
	for off := 0; off < len(raw); off += rsaBlockSize {
		m := new(big.Int).SetBytes(raw[off : off+rsaBlockSize])
		v := new(big.Int).Exp(m, rsaE, rsaN)
		block := v.Bytes()
		if len(block) == 0 {
			block = []byte{0}
		}
		idx := bytes.IndexByte(block, 0)
		if idx < 0 {
			return nil, newError(KindCipher, "115 downurl response has invalid RSA padding")
		}
		output = append(output, block[idx+1:]...)
	}
	if len(output) < 16 {
		return nil, newError(KindCipher, "115 downurl response is truncated")
	}
	body := xorBytes(output[16:], deriveKey(output[:16], 12))
	reverseBytes(body)
	return xorBytes(body, rsaKey), nil
}

// encryptDownURLPayload encodes {"pickcode":..., "user_id":...} for downurl.
func encryptDownURLPayload(payload map[string]any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(payload); err != nil {
		return "", newError(KindCipher, "115 downurl payload encode failed")
	}
	// json.Encoder appends a newline; python's json.dumps does not.
	data := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	return rsaEncode(data), nil
}

// decryptDownURLPayload decodes the downurl response into a JSON object.
func decryptDownURLPayload(encoded string) (map[string]any, error) {
	raw, err := rsaDecode(encoded)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out map[string]any
	if err := dec.Decode(&out); err != nil {
		return nil, newError(KindCipher, "115 downurl response is not JSON")
	}
	return out, nil
}
