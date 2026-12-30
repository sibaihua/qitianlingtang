package main

import (
	"sync"
	"time"
)

type qtProfileCacheEntry struct {
	info      map[string]any
	expiresAt time.Time
}

// qtProfileCache 按登录令牌缓存七天 UserService/info 的结果，
// 避免每个 /sbapi 请求都重复调用一次用户信息接口。
var qtProfileCache = struct {
	mu    sync.RWMutex
	items map[string]qtProfileCacheEntry
}{items: map[string]qtProfileCacheEntry{}}

const qtProfileCacheTTL = 10 * time.Minute

func qtProfileCacheGet(token string) (map[string]any, bool) {
	if token == "" {
		return nil, false
	}
	qtProfileCache.mu.RLock()
	entry, ok := qtProfileCache.items[token]
	qtProfileCache.mu.RUnlock()
	if !ok || time.Now().After(entry.expiresAt) {
		return nil, false
	}
	return cloneAnyMap(entry.info), true
}

func qtProfileCachePut(token string, info map[string]any) {
	if token == "" || len(info) == 0 {
		return
	}
	now := time.Now()
	qtProfileCache.mu.Lock()
	if len(qtProfileCache.items) > 500 {
		for k, v := range qtProfileCache.items {
			if now.After(v.expiresAt) {
				delete(qtProfileCache.items, k)
			}
		}
	}
	qtProfileCache.items[token] = qtProfileCacheEntry{info: cloneAnyMap(info), expiresAt: now.Add(qtProfileCacheTTL)}
	qtProfileCache.mu.Unlock()
}

func qtProfileCacheDelete(token string) {
	if token == "" {
		return
	}
	qtProfileCache.mu.Lock()
	delete(qtProfileCache.items, token)
	qtProfileCache.mu.Unlock()
}
