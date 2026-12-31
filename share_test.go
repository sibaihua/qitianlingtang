package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestShareStoreRoundTripAndPersist(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shares.json")
	store := &shareStoreType{path: path}
	now := time.Now()
	rec := &shareRecord{
		ID:        "abc123",
		CreatedAt: now,
		ExpiresAt: now.Add(time.Hour),
		Hide:      map[string]bool{"privacy": true},
		Data:      map[string]any{"meta": map[string]any{}, "detail": map[string]any{"ok": true}},
	}
	store.put(rec)

	got := store.get("abc123")
	if got == nil || got.ID != "abc123" || got.Hide["privacy"] != true {
		t.Fatalf("get after put = %#v", got)
	}

	// 新实例从磁盘载入，模拟进程重启。
	reloaded := &shareStoreType{path: path}
	got2 := reloaded.get("abc123")
	if got2 == nil {
		t.Fatal("reloaded store lost the record")
	}
	if got2.Data["detail"].(map[string]any)["ok"] != true {
		t.Fatalf("reloaded data = %#v", got2.Data)
	}
	if reloaded.get("missing") != nil {
		t.Fatal("unknown id should return nil")
	}

	// 过期记录不可读取。
	store.put(&shareRecord{ID: "old", CreatedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(-time.Hour)})
	if store.get("old") != nil {
		t.Fatal("expired record should not be returned")
	}
}

func TestShareStorePrunesToMax(t *testing.T) {
	store := &shareStoreType{path: filepath.Join(t.TempDir(), "shares.json")}
	base := time.Now()
	for i := 0; i < shareMaxRecords+5; i++ {
		store.put(&shareRecord{
			ID:        newShareID(),
			CreatedAt: base.Add(time.Duration(i) * time.Second),
			ExpiresAt: base.Add(time.Duration(i)*time.Second + time.Hour),
		})
	}
	store.mu.Lock()
	n := len(store.items)
	store.mu.Unlock()
	if n > shareMaxRecords {
		t.Fatalf("items = %d, want <= %d", n, shareMaxRecords)
	}
}

func sampleShareInputs() (map[string]any, map[string]map[string]any, map[string]any) {
	detail := map[string]any{
		"ok":                     true,
		"student":                "示例同学",
		"total_grade_percentile": "前 10%",
		"total_school_total":     800,
		"total_rank_start":       81,
		"total_rank_end":         160,
		"participant_count":      520,
		"exam":                   map[string]any{"name": "月考"},
		"detail_available":       true,
		// 与 webBuildExamDetail 的返回类型一致（[]map[string]any），而不是 JSON 往返后的 []any。
		"subjects": []map[string]any{{"name": "语文", "grade_percentile": "前 5%", "score": "120", "has_card": true}},
	}
	details := map[string]map[string]any{
		"语文": {
			"ok":         true,
			"exam":       map[string]any{"name": "月考"},
			"subject":    map[string]any{"name": "语文", "grade_percentile": "前 5%", "school_total": 520, "rank_start": 1, "rank_end": 26},
			"cards":      []string{"https://example.com/card.jpg"},
			"cards_orig": []string{"https://example.com/orig.jpg"},
			"papers":     []any{map[string]any{"subject": "语文", "urls": []string{"https://example.com/paper.jpg"}}},
			"essay":      map[string]any{"score": "48", "unit": "高三(1)班", "images": []string{"https://example.com/essay.jpg"}},
		},
	}
	meta := map[string]any{"student": "示例同学", "school": "示例中学", "grade": "G3"}
	return detail, details, meta
}

func TestShareSnapshotRedactionAllHidden(t *testing.T) {
	detail, details, meta := sampleShareInputs()
	snap := webBuildShareSnapshot(detail, details, meta, true, true, true)

	if _, ok := snap["meta"].(map[string]any)["student"]; ok {
		t.Fatal("meta should not contain student when privacy hidden")
	}
	d := snap["detail"].(map[string]any)
	if _, ok := d["student"]; ok {
		t.Fatal("detail.student should be removed")
	}
	for _, k := range []string{"total_grade_percentile", "total_school_total", "total_rank_start", "total_rank_end", "participant_count"} {
		if _, ok := d[k]; ok {
			t.Fatalf("%s should be removed when rank hidden", k)
		}
	}
	subj := d["subjects"].([]map[string]any)[0]
	if _, ok := subj["grade_percentile"]; ok {
		t.Fatal("detail subject grade_percentile should be removed")
	}
	if subj["has_card"] != false {
		t.Fatalf("detail subject has_card should be false when cards hidden: %#v", subj)
	}
	sd := snap["subjects"].(map[string]any)["语文"].(map[string]any)
	for _, k := range []string{"cards", "cards_orig", "papers"} {
		if _, ok := sd[k]; ok {
			t.Fatalf("%s should be removed when cards hidden", k)
		}
	}
	essay := sd["essay"].(map[string]any)
	if _, ok := essay["images"]; ok {
		t.Fatal("essay.images should be removed when cards hidden")
	}
	if _, ok := essay["unit"]; ok {
		t.Fatal("essay.unit should be removed when privacy hidden")
	}
	if essay["score"] != "48" {
		t.Fatalf("essay score should be kept, got %v", essay["score"])
	}
	ssubj := sd["subject"].(map[string]any)
	for _, k := range []string{"grade_percentile", "school_total", "rank_start", "rank_end"} {
		if _, ok := ssubj[k]; ok {
			t.Fatalf("subject.%s should be removed when rank hidden", k)
		}
	}
	if _, ok := sd["exam"]; ok {
		t.Fatal("duplicated exam payload should be dropped")
	}
}

func TestShareSnapshotRedactionNoneHidden(t *testing.T) {
	detail, details, meta := sampleShareInputs()
	snap := webBuildShareSnapshot(detail, details, meta, false, false, false)

	m := snap["meta"].(map[string]any)
	if m["student"] != "示例同学" || m["school"] != "示例中学" || m["grade"] != "G3" {
		t.Fatalf("meta = %#v", m)
	}
	d := snap["detail"].(map[string]any)
	if d["student"] != "示例同学" {
		t.Fatalf("student = %v", d["student"])
	}
	if d["total_grade_percentile"] != "前 10%" || d["total_rank_start"] != 81 || d["total_rank_end"] != 160 {
		t.Fatalf("total rank fields should be kept: %#v", d)
	}
	dsubj := d["subjects"].([]map[string]any)[0]
	if dsubj["has_card"] != true || dsubj["grade_percentile"] != "前 5%" {
		t.Fatalf("detail subject should be kept intact: %#v", dsubj)
	}
	sd := snap["subjects"].(map[string]any)["语文"].(map[string]any)
	if len(sd["cards"].([]string)) != 1 || len(sd["cards_orig"].([]string)) != 1 {
		t.Fatalf("cards should be kept: %#v", sd)
	}
	essay := sd["essay"].(map[string]any)
	if essay["unit"] != "高三(1)班" || len(essay["images"].([]string)) != 1 {
		t.Fatalf("essay = %#v", essay)
	}
	ssubj := sd["subject"].(map[string]any)
	if ssubj["grade_percentile"] != "前 5%" || ssubj["rank_start"] != 1 {
		t.Fatalf("subject = %#v", ssubj)
	}
}

func TestShareViewHandler(t *testing.T) {
	old := shareStore
	shareStore = &shareStoreType{path: filepath.Join(t.TempDir(), "shares.json")}
	defer func() { shareStore = old }()

	now := time.Now()
	detail, details, meta := sampleShareInputs()
	shareStore.put(&shareRecord{
		ID:        "share01",
		CreatedAt: now,
		ExpiresAt: now.Add(time.Hour),
		Hide:      map[string]bool{"privacy": true, "cards": true, "rank": false},
		Data:      webBuildShareSnapshot(detail, details, meta, true, true, false),
	})

	// 不存在的分享 → 404
	w := httptest.NewRecorder()
	handleWebShareView(w, httptest.NewRequest(http.MethodGet, "/sbapi/share/view?id=nope", nil))
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "不存在或已过期") {
		t.Fatalf("unknown share: code=%d body=%s", w.Code, w.Body.String())
	}

	// 存在的分享 → 200，且公开返回里不含已隐藏字段
	w = httptest.NewRecorder()
	handleWebShareView(w, httptest.NewRequest(http.MethodGet, "/sbapi/share/view?id=share01", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["ok"] != true || resp["id"] != "share01" {
		t.Fatalf("resp = %#v", resp)
	}
	data := resp["data"].(map[string]any)
	bodyJSON, _ := json.Marshal(data)
	if strings.Contains(string(bodyJSON), "示例同学") || strings.Contains(string(bodyJSON), "示例中学") {
		t.Fatalf("hidden privacy leaked: %s", bodyJSON)
	}
	if strings.Contains(string(bodyJSON), "card.jpg") {
		t.Fatalf("hidden cards leaked: %s", bodyJSON)
	}
	if !strings.Contains(string(bodyJSON), "前 5%") {
		t.Fatalf("visible rank info missing: %s", bodyJSON)
	}
}

func TestShareCreateRejectsAnonymousAndBadMethod(t *testing.T) {
	oldCfg := oauthCfg
	oauthCfg = &oauthConfig{}
	defer func() { oauthCfg = oldCfg }()

	w := httptest.NewRecorder()
	handleWebShareCreate(w, httptest.NewRequest(http.MethodGet, "/sbapi/share/create", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET should be 405, got %d", w.Code)
	}

	w = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/sbapi/share/create", bytes.NewBufferString(`{"guid":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	handleWebShareCreate(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous create should be 401, got %d body=%s", w.Code, w.Body.String())
	}
}
