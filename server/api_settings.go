package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/neodeng23/Vela/core/model"
)

// settingDef whitelists the settings editable from the admin UI.
type settingDef struct {
	Key         string
	Label       string
	Description string
	Secret      bool
}

var settingsWhitelist = []settingDef{
	{"tmdb.api_key", "TMDB API Key", "TMDB v3 API key；留空用内置默认 key", true},
	{"javbus.cookie", "JavBus Cookie", "JavBus 站点 Cookie（过年龄门，如 age=verified）", true},
	{"gfriends.index_path", "Gfriends 索引路径", "本地 gfriends-filetree.json 路径；留空用 <dataDir>/gfriends/gfriends-filetree.json", false},
}

func (s *server) handleListSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	items := make([]map[string]any, 0, len(settingsWhitelist))
	for _, d := range settingsWhitelist {
		v, err := s.q.GetSetting(ctx, d.Key)
		if err != nil {
			v = ""
		}
		item := map[string]any{
			"key": d.Key, "label": d.Label, "description": d.Description,
			"secret": d.Secret, "is_set": strings.TrimSpace(v) != "",
		}
		if !d.Secret {
			item["value"] = v
		}
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handlePutSetting writes one whitelisted setting; an empty value clears it.
func (s *server) handlePutSetting(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	found := false
	for _, d := range settingsWhitelist {
		if d.Key == req.Key {
			found = true
			break
		}
	}
	if !found {
		writeError(w, http.StatusBadRequest, "unknown setting key")
		return
	}
	value := strings.TrimSpace(req.Value)
	if err := s.q.SetSetting(r.Context(), model.SetSettingParams{Key: req.Key, Value: value, UpdatedAt: model.Now()}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "key": req.Key, "is_set": value != ""})
}
