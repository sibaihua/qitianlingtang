package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	defaultProgressFeedURL = "https://p.nekoark.com/pro.json"
	progressFeedCacheTTL   = 60 * time.Second
	progressFeedMaxBytes   = 4 << 20
	progressFeedTimeout    = 10 * time.Second
)

type progressFeedCacheEntry struct {
	data      map[string]any
	fetchedAt time.Time
}

var progressFeed = struct {
	mu    sync.Mutex
	entry *progressFeedCacheEntry
}{}

var progressFeedClient = &http.Client{Timeout: progressFeedTimeout}

// progressFeedURL 返回阅卷进度数据源地址，可用环境变量覆盖（默认同 p.nekoark.com 使用的 pro.json）。
func progressFeedURL() string {
	if v := strings.TrimSpace(os.Getenv("PROGRESS_FEED_URL")); v != "" {
		return v
	}
	return defaultProgressFeedURL
}

func resetProgressFeedCache() {
	progressFeed.mu.Lock()
	progressFeed.entry = nil
	progressFeed.mu.Unlock()
}

func cloneProgressMap(src map[string]any) map[string]any {
	out := make(map[string]any, len(src)+3)
	for k, v := range src {
		out[k] = v
	}
	return out
}

func fetchProgressFeed(ctx context.Context) (map[string]any, error) {
	reqCtx, cancel := context.WithTimeout(ctx, progressFeedTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, progressFeedURL(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; qitianlingtang/1.0)")
	resp, err := progressFeedClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("progress feed status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, progressFeedMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > progressFeedMaxBytes {
		return nil, fmt.Errorf("progress feed too large")
	}
	var data map[string]any
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, err
	}
	if _, ok := data["exams"].([]any); !ok {
		return nil, fmt.Errorf("progress feed missing exams")
	}
	return data, nil
}

// loadProgressFeed 读取阅卷进度数据：60 秒内复用缓存，refresh 为 true 时强制回源；
// 回源失败但存在旧缓存时返回旧数据并标记 stale。
func loadProgressFeed(ctx context.Context, refresh bool, now time.Time) (map[string]any, time.Time, bool, error) {
	progressFeed.mu.Lock()
	entry := progressFeed.entry
	if !refresh && entry != nil && now.Sub(entry.fetchedAt) < progressFeedCacheTTL {
		progressFeed.mu.Unlock()
		return cloneProgressMap(entry.data), entry.fetchedAt, false, nil
	}
	progressFeed.mu.Unlock()

	data, err := fetchProgressFeed(ctx)
	if err != nil {
		progressFeed.mu.Lock()
		old := progressFeed.entry
		progressFeed.mu.Unlock()
		if old != nil {
			return cloneProgressMap(old.data), old.fetchedAt, true, nil
		}
		return nil, time.Time{}, false, err
	}
	progressFeed.mu.Lock()
	progressFeed.entry = &progressFeedCacheEntry{data: data, fetchedAt: now}
	progressFeed.mu.Unlock()
	return cloneProgressMap(data), now, false, nil
}

// handleWebProgress 代理阅卷进度数据（GET marking-progress），数据为公开内容，不要求登录。
func handleWebProgress(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "msg": "仅支持 GET 请求"})
		return
	}
	refresh := r.URL.Query().Get("refresh") == "1"
	data, fetchedAt, stale, err := loadProgressFeed(r.Context(), refresh, time.Now())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "msg": "阅卷进度数据源暂时不可用，请稍后重试"})
		return
	}
	data["ok"] = true
	data["stale"] = stale
	data["fetched_at"] = fetchedAt.Format(time.RFC3339)
	writeJSON(w, http.StatusOK, data)
}
