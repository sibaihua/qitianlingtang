package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGuestCredentialHeaderRoundTrip(t *testing.T) {
	payload, _ := json.Marshal(map[string]string{"a": "13800000000", "p": "p@ss中文"})
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set(guestCredHeader, base64.StdEncoding.EncodeToString(payload))
	cred, ok := decodeGuestCredential(req)
	if !ok || cred.Account != "13800000000" || cred.Password != "p@ss中文" {
		t.Fatalf("decode = %+v, %v", cred, ok)
	}
	req.Header.Set(guestCredHeader, "not-base64!!")
	if _, ok := decodeGuestCredential(req); ok {
		t.Fatal("非法请求头不应解析成功")
	}
}

func TestGuestUserIDDependsOnPassword(t *testing.T) {
	a := guestUserID("13800000000", "pass-a")
	b := guestUserID("13800000000", "pass-b")
	if a == b {
		t.Fatal("不同密码应生成不同的访客标识")
	}
	if !isGuestUserKey(a) {
		t.Fatalf("guest id prefix: %s", a)
	}
	if guestUserID("13800000000", "pass-a") != a {
		t.Fatal("同一凭据应得到相同标识")
	}
}

func TestGuestStorageNeverTouchesPersistentStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	t.Setenv("JSON_STORE_PATH", path)
	old := dataStore
	dataStore = NewJSONStore()
	defer func() { dataStore = old }()

	uid := guestUserID("13800000000", "secret-pass")
	opWrite(uid, map[string]any{"Return": true, "mode": "qt", "zh": "13800000000", "pw": "secret-pass"})
	if got := asString(opView(uid)["pw"]); got != "secret-pass" {
		t.Fatalf("guest view pw = %q", got)
	}
	opWriteQTStudentExamCache(uid, []map[string]any{{"examGuid": "g1"}}, qtStudentExamCacheTTL)
	if got := opViewQTStudentExamCache(uid); len(got) != 1 {
		t.Fatalf("guest cache len = %d", len(got))
	}

	raw, err := os.ReadFile(path)
	if err == nil && len(raw) > 0 {
		if strings.Contains(string(raw), "secret-pass") || strings.Contains(string(raw), uid) {
			t.Fatal("访客凭据与缓存不应写入 data.json")
		}
	}
	opDeleteQTStudentExamCache(uid)
	opDelete(uid)
	if v := opView(uid); v["Return"] == true {
		t.Fatal("删除后不应再能读到访客记录")
	}
}
