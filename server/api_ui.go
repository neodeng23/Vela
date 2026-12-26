package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/neodeng23/Vela/core/model"
)

// UI preferences persisted in the setting table so browser refreshes (and
// other origins/devices) keep the same state instead of falling back to
// localStorage defaults. Currently only the sidebar library filter.
const uiLibraryFilterKey = "ui.library_filter"

type uiLibraryFilter struct {
	Disabled []int64 `json:"disabled"`
}

func (s *server) handleGetUILibraryFilter(w http.ResponseWriter, r *http.Request) {
	out := uiLibraryFilter{Disabled: []int64{}}
	raw, err := s.q.GetSetting(r.Context(), uiLibraryFilterKey)
	configured := err == nil && strings.TrimSpace(raw) != ""
	if configured {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	if out.Disabled == nil {
		out.Disabled = []int64{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"disabled": out.Disabled, "configured": configured})
}

func (s *server) handlePutUILibraryFilter(w http.ResponseWriter, r *http.Request) {
	var req uiLibraryFilter
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	seen := map[int64]bool{}
	clean := make([]int64, 0, len(req.Disabled))
	for _, id := range req.Disabled {
		if id > 0 && !seen[id] {
			seen[id] = true
			clean = append(clean, id)
		}
	}
	raw, _ := json.Marshal(uiLibraryFilter{Disabled: clean})
	if err := s.q.SetSetting(r.Context(), model.SetSettingParams{
		Key: uiLibraryFilterKey, Value: string(raw), UpdatedAt: model.Now(),
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "disabled": clean})
}
