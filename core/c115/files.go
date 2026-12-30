package c115

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// Entry is a file or directory in 115.
type Entry struct {
	ID         string // fid for files, cid for directories
	ParentID   string // parent cid
	Name       string
	IsDir      bool
	Size       int64
	SHA1       string
	Pickcode   string
	ModifiedAt int64 // unix seconds
	IsVideo    bool
}

func entryFromMap(m map[string]any) Entry {
	_, hasFID := m["fid"]
	isDir := !hasFID
	e := Entry{
		Name:       asString(m["n"]),
		IsDir:      isDir,
		Size:       asInt64(m["s"]),
		Pickcode:   asString(m["pc"]),
		ModifiedAt: asInt64(m["te"]),
		IsVideo:    truthy(m["iv"]),
	}
	if isDir {
		e.ID = asString(m["cid"])
		e.ParentID = asString(m["pid"])
	} else {
		e.ID = asString(m["fid"])
		e.ParentID = asString(m["cid"])
		e.SHA1 = asString(m["sha"])
	}
	return e
}

// ListDir returns one page of a directory listing.
func (c *Client) ListDir(ctx context.Context, cid string, offset, limit int) ([]Entry, int, error) {
	if cid == "" || limit < 1 || limit > 1150 {
		return nil, 0, newError(KindRequest, "invalid 115 directory page arguments")
	}
	params := url.Values{
		"aid":      {"1"},
		"cid":      {cid},
		"offset":   {strconv.Itoa(offset)},
		"limit":    {strconv.Itoa(limit)},
		"show_dir": {"1"},
	}
	payload, err := c.jsonCall(ctx, apiRequest{url: c.ep.webapi + "/files", params: params}, false)
	if err != nil {
		return nil, 0, err
	}
	return directoryPage(payload, cid, offset)
}

func directoryPage(payload map[string]any, cid string, offset int) ([]Entry, int, error) {
	if responseCID := asString(payload["cid"]); responseCID != "" && responseCID != cid {
		return nil, 0, newError(KindNotFound, "115 directory not found")
	}
	total := asInt(payload["count"])
	rows, ok := payload["data"].([]any)
	if !ok {
		return nil, 0, newError(KindRequest, "115 directory listing is incomplete")
	}
	entries := make([]Entry, 0, len(rows))
	for _, row := range rows {
		m, ok := row.(map[string]any)
		if !ok {
			return nil, 0, newError(KindRequest, "115 directory listing entry is invalid")
		}
		entries = append(entries, entryFromMap(m))
	}
	if total < 0 || len(entries) > total || (len(entries) == 0 && offset < total) {
		return nil, 0, newError(KindRequest, "115 directory listing is incomplete")
	}
	return entries, total, nil
}

// ListAllDir returns every entry of a directory, paging through the API.
func (c *Client) ListAllDir(ctx context.Context, cid string) ([]Entry, error) {
	var all []Entry
	offset := 0
	for {
		page, total, err := c.ListDir(ctx, cid, offset, 1150)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		offset += len(page)
		if len(page) == 0 || offset >= total {
			return all, nil
		}
	}
}

// WalkFiles lists every file below cid using 115's server-side recursive mode.
// Directories are not yielded. fn is called for each file in listing order.
func (c *Client) WalkFiles(ctx context.Context, cid string, fn func(Entry) error, onPage func(offset, total int)) error {
	if cid == "" {
		return newError(KindRequest, "115 directory id is required")
	}
	offset := 0
	total := -1
	for total < 0 || offset < total {
		params := url.Values{
			"aid":      {"1"},
			"cid":      {cid},
			"offset":   {strconv.Itoa(offset)},
			"limit":    {"1150"},
			"show_dir": {"0"},
			"cur":      {"0"},
			"o":        {"file_name"},
			"asc":      {"1"},
		}
		payload, err := c.jsonCall(ctx, apiRequest{url: c.ep.webapi + "/files", params: params}, false)
		if err != nil {
			return err
		}
		entries, n, err := directoryPage(payload, cid, offset)
		if err != nil {
			return err
		}
		total = n
		if len(entries) == 0 {
			if onPage != nil {
				onPage(offset, total)
			}
			return nil
		}
		for _, e := range entries {
			if e.IsDir {
				continue
			}
			if err := fn(e); err != nil {
				return err
			}
		}
		offset += len(entries)
		if onPage != nil {
			onPage(offset, total)
		}
	}
	return nil
}

func (c *Client) fileInfo(ctx context.Context, key, value string) (*Entry, error) {
	if value == "" {
		return nil, newError(KindRequest, key+" is required")
	}
	params := url.Values{key: {value}}
	payload, err := c.jsonCall(ctx, apiRequest{url: c.ep.webapi + "/files/get_info", params: params}, false)
	if err != nil {
		return nil, err
	}
	rows, _ := payload["data"].([]any)
	if len(rows) == 0 {
		return nil, newError(KindNotFound, "115 file not found")
	}
	m, ok := rows[0].(map[string]any)
	if !ok {
		return nil, newError(KindNotFound, "115 file not found")
	}
	if updated := normalizeFileInfo(m); updated != nil {
		e := entryFromMap(updated)
		return &e, nil
	}
	return nil, newError(KindNotFound, "115 file not found")
}

// normalizeFileInfo fills fid from file_id when 115 returns the newer shape.
func normalizeFileInfo(m map[string]any) map[string]any {
	if asString(m["fid"]) == "" && asString(m["file_id"]) != "" {
		m["fid"] = m["file_id"]
	}
	if asString(m["fid"]) == "" {
		return nil
	}
	return m
}

// GetFileByID fetches file info by file id (fid).
func (c *Client) GetFileByID(ctx context.Context, fid string) (*Entry, error) {
	return c.fileInfo(ctx, "file_id", fid)
}

// GetFileByPickcode fetches file info by pickcode.
func (c *Client) GetFileByPickcode(ctx context.Context, pickcode string) (*Entry, error) {
	return c.fileInfo(ctx, "pick_code", pickcode)
}

// Mkdir creates a directory under parentCID and returns its cid.
func (c *Client) Mkdir(ctx context.Context, parentCID, name string) (string, error) {
	form := url.Values{"pid": {parentCID}, "cname": {name}}
	payload, err := c.jsonCall(ctx, apiRequest{method: http.MethodPost, url: c.ep.webapi + "/files/add", form: form}, false)
	if err != nil {
		return "", err
	}
	cid := asString(payload["category_id"])
	if cid == "" {
		cid = asString(payload["cid"])
	}
	if cid == "" {
		cid = asString(payload["file_id"])
	}
	if cid == "" {
		return "", newError(KindRequest, "115 mkdir returned no directory id")
	}
	return cid, nil
}

func fileIDsForm(fids []string, parentCID string) url.Values {
	form := url.Values{}
	for i, id := range fids {
		form.Set(fmt.Sprintf("fid[%d]", i), id)
	}
	if parentCID != "" {
		form.Set("pid", parentCID)
	}
	return form
}

// Move moves files (fids) into parentCID.
func (c *Client) Move(ctx context.Context, fids []string, parentCID string) error {
	if len(fids) == 0 || parentCID == "" {
		return newError(KindRequest, "file ids and destination directory are required")
	}
	form := fileIDsForm(fids, parentCID)
	_, err := c.jsonCall(ctx, apiRequest{method: http.MethodPost, url: c.ep.webapi + "/files/move", form: form}, false)
	return err
}

// Delete moves files to the 115 recycle bin.
func (c *Client) Delete(ctx context.Context, fids []string, parentCID string) error {
	if len(fids) == 0 {
		return newError(KindRequest, "file ids are required")
	}
	form := fileIDsForm(fids, parentCID)
	_, err := c.jsonCall(ctx, apiRequest{method: http.MethodPost, url: c.ep.webapi + "/rb/delete", form: form}, false)
	return err
}

// Rename renames a file to newName (same extension only: 115's API refuses to
// change a file's extension).
func (c *Client) Rename(ctx context.Context, fid, newName string) error {
	if fid == "" || newName == "" {
		return newError(KindRequest, "file id and new name are required")
	}
	form := url.Values{
		"files_new_name[" + fid + "]": {newName},
	}
	_, err := c.jsonCall(ctx, apiRequest{method: http.MethodPost, url: c.ep.webapi + "/files/batch_rename", form: form}, false)
	return err
}

// PathNode is one directory in a 115 directory's ancestor chain.
type PathNode struct {
	ID   string
	Name string
}

// CategoryPath returns a directory's own name and its ancestor chain (root
// first, excluding the directory itself). 115 returns the chain in `paths`.
func (c *Client) CategoryPath(ctx context.Context, cid string) (string, []PathNode, error) {
	if cid == "" {
		return "", nil, newError(KindRequest, "cid is required")
	}
	params := url.Values{"cid": {cid}}
	payload, err := c.jsonCall(ctx, apiRequest{url: c.ep.webapi + "/category/get", params: params}, false)
	if err != nil {
		return "", nil, err
	}
	name := asString(payload["file_name"])
	if name == "" {
		return "", nil, newError(KindNotFound, "115 directory not found")
	}
	var out []PathNode
	if rows, ok := payload["paths"].([]any); ok {
		for _, row := range rows {
			m, ok := row.(map[string]any)
			if !ok {
				continue
			}
			out = append(out, PathNode{ID: asString(m["file_id"]), Name: asString(m["file_name"])})
		}
	}
	return name, out, nil
}
