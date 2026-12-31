package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGuestTokenHeader(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set(guestTokenHeader, "tok-abc123")
	token, ok := decodeGuestToken(req)
	if !ok || token != "tok-abc123" {
		t.Fatalf("decode token = %q, %v", token, ok)
	}
	req.Header.Set(guestTokenHeader, "")
	if _, ok := decodeGuestToken(req); ok {
		t.Fatal("空 token 不应解析成功")
	}
	req.Header.Set(guestTokenHeader, strings.Repeat("a", guestTokenMaxLength+1))
	if _, ok := decodeGuestToken(req); ok {
		t.Fatal("超长 token 不应解析成功")
	}
}

func TestGuestTokenUserIDDependsOnToken(t *testing.T) {
	a := guestTokenUserID("token-a")
	b := guestTokenUserID("token-b")
	if a == b {
		t.Fatal("不同 token 应生成不同的访客标识")
	}
	if !isGuestUserKey(a) {
		t.Fatalf("guest id prefix: %s", a)
	}
	if guestTokenUserID("token-a") != a {
		t.Fatal("同一 token 应得到相同标识")
	}
}

func TestGuestStorageNeverTouchesPersistentStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	t.Setenv("JSON_STORE_PATH", path)
	old := dataStore
	dataStore = NewJSONStore()
	defer func() { dataStore = old }()

	uid := guestTokenUserID("token-secret")
	opWrite(uid, map[string]any{"Return": true, "mode": "qt", "token": "token-secret", "guest_token": true})
	if got := asString(opView(uid)["token"]); got != "token-secret" {
		t.Fatalf("guest view token = %q", got)
	}
	opWriteQTStudentExamCache(uid, []map[string]any{{"examGuid": "g1"}}, qtStudentExamCacheTTL)
	if got := opViewQTStudentExamCache(uid); len(got) != 1 {
		t.Fatalf("guest cache len = %d", len(got))
	}

	raw, err := os.ReadFile(path)
	if err == nil && len(raw) > 0 {
		if strings.Contains(string(raw), "token-secret") || strings.Contains(string(raw), uid) {
			t.Fatal("访客 token 与缓存不应写入 data.json")
		}
	}
	opDeleteQTStudentExamCache(uid)
	opDelete(uid)
	if v := opView(uid); v["Return"] == true {
		t.Fatal("删除后不应再能读到访客记录")
	}
}
