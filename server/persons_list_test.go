package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestPersonsListProfileSortAndCupFilter(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-31T00:00:00Z"
	add := func(name, cat string, birthday, height, cup any) int64 {
		return mustInsert(t, db,
			`INSERT INTO person (name, normalized_name, category, birthday, height_cm, cup, updated_at, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			name, strings.ToLower(name), cat, birthday, height, cup, now, now)
	}
	add("Young", "western_adult", "2002-05-01", 172, "D")
	add("Mid", "western_adult", "1990-03-04", 165, "F")
	add("Old", "western_adult", "1979-11-12", 180, "B")
	add("NoData", "western_adult", nil, nil, nil)
	add("Other", "japanese_adult", "1985-01-01", 158, "G")

	h := s.routes()
	list := func(query string) []personJSON {
		t.Helper()
		rec := doRequest(h, http.MethodGet, "/api/persons?"+query, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/persons?%s = %d %s", query, rec.Code, rec.Body.String())
		}
		var body struct {
			Items []personJSON `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return body.Items
	}
	names := func(items []personJSON) string {
		out := make([]string, 0, len(items))
		for _, it := range items {
			out = append(out, it.Name)
		}
		return strings.Join(out, ",")
	}

	// 资料字段进了列表响应（排序依赖它们）。
	items := list("category=western_adult&sort=height&order=asc")
	if got := names(items); got != "Mid,Young,Old,NoData" {
		t.Fatalf("height asc = %s", got)
	}
	if items[0].HeightCm != 165 || items[0].Cup != "F" || items[0].Birthday != "1990-03-04" {
		t.Fatalf("list item missing profile fields: %+v", items[0])
	}
	if got := names(list("category=western_adult&sort=height&order=desc")); got != "Old,Young,Mid,NoData" {
		t.Fatalf("height desc = %s", got)
	}
	// 年龄 asc = 年轻→年长；desc = 年长→年轻。
	if got := names(list("category=western_adult&sort=age&order=asc")); got != "Young,Mid,Old,NoData" {
		t.Fatalf("age asc = %s", got)
	}
	if got := names(list("category=western_adult&sort=age&order=desc")); got != "Old,Mid,Young,NoData" {
		t.Fatalf("age desc = %s", got)
	}
	if got := names(list("category=western_adult&sort=cup&order=asc")); got != "Old,Young,Mid,NoData" {
		t.Fatalf("cup asc = %s", got)
	}
	if got := names(list("category=western_adult&sort=cup&order=desc")); got != "Mid,Young,Old,NoData" {
		t.Fatalf("cup desc = %s", got)
	}
	// 罩杯筛选（逗号多选，大小写不敏感）。
	if got := names(list("category=western_adult&cup=d,F")); got != "Mid,Young" {
		t.Fatalf("cup filter = %s", got)
	}
	if got := names(list("category=western_adult&cup=A")); got != "" {
		t.Fatalf("cup filter miss = %s", got)
	}
	// 无 sort 时保持原来的按作品数排序（不报错）。
	if got := names(list("category=western_adult")); len(got) == 0 {
		t.Fatal("default list empty")
	}
	if rec := doRequest(h, http.MethodGet, "/api/persons?sort=unknown", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid sort = %d", rec.Code)
	}
}
