package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// shareTTL 分享报告的有效期：到期后链接自动失效。
	shareTTL = 7 * 24 * time.Hour
	// shareMaxRecords 分享快照的最大保留数量，超出时丢弃最早的记录。
	shareMaxRecords = 500
)

// shareRecord 是一次“分享报告”的不可变快照：只保存生成时已按用户选择脱敏后的内容，不含任何凭据。
type shareRecord struct {
	ID        string          `json:"id"`
	CreatedAt time.Time       `json:"created_at"`
	ExpiresAt time.Time       `json:"expires_at"`
	Hide      map[string]bool `json:"hide"`
	Data      map[string]any  `json:"data"`
}

type shareStoreType struct {
	mu     sync.Mutex
	path   string
	loaded bool
	items  map[string]*shareRecord
}

var shareStore = &shareStoreType{items: map[string]*shareRecord{}}

// shareStorePath 返回分享快照的持久化文件路径，可通过 SHARES_FILE 覆盖。
func shareStorePath() string {
	if p := strings.TrimSpace(os.Getenv("SHARES_FILE")); p != "" {
		return p
	}
	return "shares.json"
}

// ensureLoadedLocked 首次访问时从磁盘载入快照并清掉已过期的记录（调用方需持有锁）。
func (s *shareStoreType) ensureLoadedLocked() {
	if s.loaded {
		return
	}
	s.loaded = true
	if s.path == "" {
		s.path = shareStorePath()
	}
	if s.items == nil {
		s.items = map[string]*shareRecord{}
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var file struct {
		Records []*shareRecord `json:"records"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		log.Printf("share store: ignore unreadable file %s: %v", s.path, err)
		return
	}
	now := time.Now()
	for _, rec := range file.Records {
		if rec == nil || rec.ID == "" || !rec.ExpiresAt.After(now) {
			continue
		}
		s.items[rec.ID] = rec
	}
}

// persistLocked 把未过期的快照写回磁盘（原子替换，权限 0600）。
func (s *shareStoreType) persistLocked() {
	if s.path == "" {
		s.path = shareStorePath()
	}
	now := time.Now()
	recs := make([]*shareRecord, 0, len(s.items))
	for id, rec := range s.items {
		if rec == nil || !rec.ExpiresAt.After(now) {
			delete(s.items, id)
			continue
		}
		recs = append(recs, rec)
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].CreatedAt.After(recs[j].CreatedAt) })
	if len(recs) > shareMaxRecords {
		for _, rec := range recs[shareMaxRecords:] {
			delete(s.items, rec.ID)
		}
		recs = recs[:shareMaxRecords]
	}
	buf, err := json.Marshal(map[string]any{"records": recs})
	if err != nil {
		log.Printf("share store: marshal failed: %v", err)
		return
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, buf, 0o600); err != nil {
		log.Printf("share store: write %s failed: %v", tmp, err)
		return
	}
	if err := os.Rename(tmp, s.path); err != nil {
		log.Printf("share store: rename %s failed: %v", s.path, err)
	}
}

// put 保存一条分享快照并落盘。
func (s *shareStoreType) put(rec *shareRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	s.items[rec.ID] = rec
	s.persistLocked()
}

// get 读取一条未过期的分享快照；过期或不存在时返回 nil。
func (s *shareStoreType) get(id string) *shareRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked()
	rec := s.items[id]
	if rec == nil {
		return nil
	}
	if !rec.ExpiresAt.After(time.Now()) {
		delete(s.items, id)
		s.persistLocked()
		return nil
	}
	return rec
}

// newShareID 生成 20 位十六进制随机标识（80 bit 熵），不可枚举。
func newShareID() string {
	buf := make([]byte, 10)
	if _, err := rand.Read(buf); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format("20060102150405.000")))
	}
	return hex.EncodeToString(buf)
}
