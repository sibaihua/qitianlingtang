package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestWebProgressProxyAndCache(t *testing.T) {
	resetProgressFeedCache()
	var hits int32
	var fail int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		if atomic.LoadInt32(&fail) == 1 {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":1,"generated_at":"2026-12-31 22:53:34","refresh_interval_seconds":600,"exams":[{"exam_id":25,"subjects":[{"subject":"语文","progress":100}]}]}`))
	}))
	defer upstream.Close()
	t.Setenv("PROGRESS_FEED_URL", upstream.URL)

	do := func(query string) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/sbapi/marking-progress"+query, nil)
		rec := httptest.NewRecorder()
		handleWebProgress(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		return out
	}

	first := do("")
	if first["ok"] != true || first["stale"] != false {
		t.Fatalf("first response = %#v", first)
	}
	if got := len(asSlice(first["exams"])); got != 1 {
		t.Fatalf("exams len = %d, want 1", got)
	}
	// 60 秒内重复请求应命中缓存，不再回源。
	do("")
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("upstream hits = %d, want 1 (cached)", got)
	}
	// refresh=1 强制回源。
	do("?refresh=1")
	if got := atomic.LoadInt32(&hits); got != 2 {
		t.Fatalf("upstream hits after refresh = %d, want 2", got)
	}
	// 回源失败时退回上次缓存并标记 stale。
	atomic.StoreInt32(&fail, 1)
	stale := do("?refresh=1")
	if stale["stale"] != true || stale["ok"] != true {
		t.Fatalf("stale response = %#v", stale)
	}
	if got := len(asSlice(stale["exams"])); got != 1 {
		t.Fatalf("stale exams len = %d, want 1", got)
	}
}

func TestWebProgressUpstreamUnavailable(t *testing.T) {
	resetProgressFeedCache()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer upstream.Close()
	t.Setenv("PROGRESS_FEED_URL", upstream.URL)

	req := httptest.NewRequest(http.MethodGet, "/sbapi/marking-progress", nil)
	rec := httptest.NewRecorder()
	handleWebProgress(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502, body = %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if out["ok"] != false {
		t.Fatalf("ok = %#v, want false", out["ok"])
	}
}

func TestWebProgressRejectsBadUpstream(t *testing.T) {
	resetProgressFeedCache()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":1}`))
	}))
	defer upstream.Close()
	t.Setenv("PROGRESS_FEED_URL", upstream.URL)

	if _, err := fetchProgressFeed(t.Context()); err == nil {
		t.Fatal("expected error for upstream payload without exams")
	}
}

func TestLoadProgressFeedCacheExpiry(t *testing.T) {
	resetProgressFeedCache()
	var hits int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write([]byte(`{"exams":[]}`))
	}))
	defer upstream.Close()
	t.Setenv("PROGRESS_FEED_URL", upstream.URL)

	now := time.Now()
	if _, _, _, err := loadProgressFeed(t.Context(), false, now); err != nil {
		t.Fatalf("first load: %v", err)
	}
	if _, _, _, err := loadProgressFeed(t.Context(), false, now.Add(30*time.Second)); err != nil {
		t.Fatalf("cached load: %v", err)
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("hits within TTL = %d, want 1", got)
	}
	if _, _, _, err := loadProgressFeed(t.Context(), false, now.Add(progressFeedCacheTTL+time.Second)); err != nil {
		t.Fatalf("expired load: %v", err)
	}
	if got := atomic.LoadInt32(&hits); got != 2 {
		t.Fatalf("hits after TTL = %d, want 2", got)
	}
}
