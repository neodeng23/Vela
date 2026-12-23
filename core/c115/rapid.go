package c115

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type transferState struct {
	mu         sync.Mutex
	userkeys   map[string]string
	appVersion string
}

func newTransferState() *transferState {
	return &transferState{userkeys: map[string]string{}}
}

var uidSSOEnt = regexp.MustCompile(`^\d+_([A-Z]\d)_`)

func (c *Client) rapidUploadProtocol() (string, error) {
	c.mu.Lock()
	uid := c.cookies["UID"]
	c.mu.Unlock()
	m := uidSSOEnt.FindStringSubmatch(uid)
	if m == nil {
		return "", newError(KindAuth, "115 rapid upload requires a device cookie (ssoent F1/R1/R2)")
	}
	switch m[1] {
	case "F1":
		return "android", nil
	case "R1", "R2":
		return "web", nil
	}
	return "", newError(KindAuth, "115 rapid upload requires an Android or mini-program cookie")
}

func (c *Client) uploadUserkey(ctx context.Context, protocol string) (string, error) {
	c.xfer.mu.Lock()
	if v := c.xfer.userkeys[protocol]; v != "" {
		c.xfer.mu.Unlock()
		return v, nil
	}
	c.xfer.mu.Unlock()

	endpoint := c.ep.proapi + "/app/uploadinfo"
	if protocol == "android" {
		endpoint = c.ep.proapi + "/android/2.0/user/upload_key"
	}
	payload, err := c.jsonCall(ctx, apiRequest{url: endpoint}, false)
	if err != nil {
		return "", err
	}
	userkey := asString(payload["userkey"])
	if userkey == "" {
		userkey = asString(payload["user_key"])
	}
	if data, ok := payload["data"].(map[string]any); ok && userkey == "" {
		userkey = asString(data["userkey"])
		if userkey == "" {
			userkey = asString(data["user_key"])
		}
	}
	if userkey == "" {
		return "", newError(KindRequest, "115 upload userkey missing")
	}
	c.xfer.mu.Lock()
	c.xfer.userkeys[protocol] = userkey
	c.xfer.mu.Unlock()
	return userkey, nil
}

func (c *Client) uploadAppVersion(ctx context.Context) (string, error) {
	c.xfer.mu.Lock()
	v := c.xfer.appVersion
	c.xfer.mu.Unlock()
	if v != "" {
		return v, nil
	}
	payload, err := c.jsonCall(ctx, apiRequest{
		url:     c.ep.appversion + "/1.0/web/1.0/api/getMultiVer",
		headers: map[string]string{"Cookie": ""},
	}, true)
	if err != nil {
		return "", err
	}
	data, _ := payload["data"].(map[string]any)
	android, _ := data["Android"].(map[string]any)
	v = asString(android["version_code"])
	if v == "" {
		return "", newError(KindRequest, "115 upload app version missing")
	}
	c.xfer.mu.Lock()
	c.xfer.appVersion = v
	c.xfer.mu.Unlock()
	return v, nil
}

type rapidUploadParams struct {
	fileName  string
	sizeBytes int64
	sha1      string
	parentCID string
	signKey   string
	signVal   string
}

func (c *Client) uploadInit(ctx context.Context, p rapidUploadParams) (map[string]any, error) {
	protocol, err := c.rapidUploadProtocol()
	if err != nil {
		return nil, err
	}
	userkey, err := c.uploadUserkey(ctx, protocol)
	if err != nil {
		return nil, err
	}
	appversion, err := c.uploadAppVersion(ctx)
	if err != nil {
		return nil, err
	}
	payload := map[string]string{
		"appversion": appversion,
		"fileid":     strings.ToUpper(p.sha1),
		"filename":   p.fileName,
		"filesize":   strconv.FormatInt(p.sizeBytes, 10),
		"target":     "U_1_" + p.parentCID,
		"sign_key":   p.signKey,
		"sign_val":   p.signVal,
		"topupload":  "true",
		"userid":     c.userID,
		"userkey":    userkey,
	}
	params, body := makeUploadPayload(payload, time.Now().Unix())
	resp, err := c.do(ctx, apiRequest{
		method: http.MethodPost,
		url:    c.ep.uplb + "/4.0/initupload.php",
		params: params,
		body:   body,
		headers: map[string]string{
			"Content-Type": "application/x-www-form-urlencoded",
			"Origin":       "https://115.com",
			"Referer":      "https://115.com/",
			"User-Agent":   "Mozilla/5.0 115disk/" + appversion + " 115Browser/" + appversion + " 115wangpan_android/" + appversion,
		},
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	content, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, newError(KindRequest, "115 upload init response read failed")
	}
	out, err := decryptUploadResponse(content)
	if err != nil {
		return nil, err
	}
	if st, ok := out["state"]; ok && !truthy(st) {
		return nil, errorFromPayload(out, c.ep.uplb+"/4.0/initupload.php")
	}
	return out, nil
}

func uploadData(payload map[string]any) (map[string]any, error) {
	data, ok := payload["data"].(map[string]any)
	if !ok {
		if _, hasStatus := payload["status"]; !hasStatus {
			return nil, newError(KindRequest, "115 upload init response missing data")
		}
		data = payload
	}
	statuscode := asInt(data["statuscode"])
	if statuscode != 0 && statuscode != 701 {
		return nil, newError(KindRequest, "115 upload init rejected")
	}
	return data, nil
}

func parseSignCheck(signCheck string, size int64) (int64, int64, error) {
	parts := strings.SplitN(signCheck, "-", 2)
	if len(parts) != 2 {
		return 0, 0, newError(KindRequest, "115 sign_check invalid")
	}
	start, err1 := strconv.ParseInt(parts[0], 10, 64)
	end, err2 := strconv.ParseInt(parts[1], 10, 64)
	if err1 != nil || err2 != nil || start < 0 || end < start || end >= size {
		return 0, 0, newError(KindRequest, "115 sign_check out of range")
	}
	return start, end, nil
}

// rangeSHA1 hashes the inclusive byte range [start, end] of a 115 file.
func (c *Client) rangeSHA1(ctx context.Context, pickcode string, start, end int64) (string, error) {
	r, err := c.NewRangeReader(ctx, pickcode)
	if err != nil {
		return "", err
	}
	buf := make([]byte, end-start+1)
	if _, err := r.ReadAt(buf, start); err != nil && err != io.EOF {
		return "", err
	}
	sum := sha1.Sum(buf)
	return strings.ToUpper(hex.EncodeToString(sum[:])), nil
}

func (c *Client) waitPickcodeIndexed(ctx context.Context, pickcode string) (*Entry, error) {
	delays := []time.Duration{0, 300 * time.Millisecond, 800 * time.Millisecond, 1500 * time.Millisecond, 2500 * time.Millisecond}
	var lastErr error
	for _, d := range delays {
		if d > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(d):
			}
		}
		e, err := c.GetFileByPickcode(ctx, pickcode)
		if err == nil {
			return e, nil
		}
		if !IsKind(err, KindNotFound) {
			return nil, err
		}
		lastErr = err
	}
	return nil, lastErr
}

// RapidUpload creates a new file entry with the given content identity without
// uploading bytes (115 "秒传"). sourcePickcode is only needed if 115 asks for
// a range checksum (status 7).
func (c *Client) RapidUpload(ctx context.Context, fileName string, sizeBytes int64, sha1Hex, parentCID, sourcePickcode string) (*Entry, error) {
	if fileName == "" || strings.ContainsAny(fileName, `/\`) {
		return nil, newError(KindRequest, "invalid 115 upload filename")
	}
	if sizeBytes < 0 || parentCID == "" {
		return nil, newError(KindRequest, "invalid 115 rapid upload arguments")
	}
	sha1Hex = strings.ToUpper(sha1Hex)
	if len(sha1Hex) != 40 {
		return nil, newError(KindRequest, "invalid 115 rapid upload sha1")
	}

	resp, err := c.uploadInit(ctx, rapidUploadParams{
		fileName:  fileName,
		sizeBytes: sizeBytes,
		sha1:      sha1Hex,
		parentCID: parentCID,
	})
	if err != nil {
		return nil, err
	}
	data, err := uploadData(resp)
	if err != nil {
		return nil, err
	}
	status := asInt(data["status"])
	if status == 7 {
		signKey := asString(data["sign_key"])
		signCheck := asString(data["sign_check"])
		if signKey == "" || signCheck == "" {
			return nil, newError(KindRequest, "115 rapid upload sign response incomplete")
		}
		if sourcePickcode == "" {
			return nil, newError(KindRequest, "115 rapid upload asks for range check but no source is available")
		}
		start, end, err := parseSignCheck(signCheck, sizeBytes)
		if err != nil {
			return nil, err
		}
		signVal, err := c.rangeSHA1(ctx, sourcePickcode, start, end)
		if err != nil {
			return nil, err
		}
		resp, err = c.uploadInit(ctx, rapidUploadParams{
			fileName:  fileName,
			sizeBytes: sizeBytes,
			sha1:      sha1Hex,
			parentCID: parentCID,
			signKey:   signKey,
			signVal:   signVal,
		})
		if err != nil {
			return nil, err
		}
		data, err = uploadData(resp)
		if err != nil {
			return nil, err
		}
		status = asInt(data["status"])
	}
	switch status {
	case 1:
		return nil, newError(KindRequest, "115 rapid upload not hit")
	case 2:
		pickcode := asString(data["pick_code"])
		if pickcode == "" {
			pickcode = asString(data["pickcode"])
		}
		if pickcode == "" {
			return nil, newError(KindRequest, "115 rapid upload response missing pickcode")
		}
		return c.waitPickcodeIndexed(ctx, pickcode)
	}
	return nil, newError(KindRequest, "115 rapid upload returned unexpected status")
}

// RenameByRapid renames a file by rapid-uploading the same content under the
// new name and deleting the old file. Needed when the extension changes
// (115's batch_rename cannot change extensions).
func (c *Client) RenameByRapid(ctx context.Context, old *Entry, newName string) (*Entry, error) {
	if old == nil || old.ID == "" || old.ParentID == "" || old.Size <= 0 || old.SHA1 == "" {
		return nil, newError(KindRequest, "115 rename requires file id, parent, size and sha1")
	}
	created, err := c.RapidUpload(ctx, newName, old.Size, old.SHA1, old.ParentID, old.Pickcode)
	if err != nil {
		return nil, err
	}
	if err := c.Delete(ctx, []string{old.ID}, old.ParentID); err != nil {
		// Best effort rollback: remove the newly created copy.
		_ = c.Delete(ctx, []string{created.ID}, old.ParentID)
		return nil, err
	}
	return created, nil
}
