package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sampleVaultBlob(t *testing.T) map[string]any {
	t.Helper()
	salt := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 16))
	nonce := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 12))
	ct := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{3}, 40))
	return map[string]any{
		"v": 1, "kdf": "PBKDF2-SHA256", "iter": 210000,
		"salt": salt, "nonce": nonce, "ct": ct,
	}
}

func TestVaultNormalizeBlob(t *testing.T) {
	blob, ok := vaultNormalizeBlob(sampleVaultBlob(t))
	if !ok || asInt(blob["iter"]) != 210000 || asString(blob["kdf"]) != "PBKDF2-SHA256" {
		t.Fatalf("valid blob rejected: %#v", blob)
	}
	bad := sampleVaultBlob(t)
	bad["kdf"] = "plain"
	if _, ok := vaultNormalizeBlob(bad); ok {
		t.Fatal("unsupported kdf should be rejected")
	}
	bad = sampleVaultBlob(t)
	bad["iter"] = 1000
	if _, ok := vaultNormalizeBlob(bad); ok {
		t.Fatal("too small iteration count should be rejected")
	}
	bad = sampleVaultBlob(t)
	bad["nonce"] = base64.StdEncoding.EncodeToString([]byte("short"))
	if _, ok := vaultNormalizeBlob(bad); ok {
		t.Fatal("invalid nonce size should be rejected")
	}
	if _, ok := vaultNormalizeBlob(nil); ok {
		t.Fatal("nil blob should be rejected")
	}
}

func TestMaskVaultAccount(t *testing.T) {
	cases := map[string]string{
		"13800138000":    "138****8000",
		"student@qq.com": "st***@qq.com",
		"abc":            "a***",
		"":               "",
	}
	for in, want := range cases {
		if got := maskVaultAccount(in); got != want {
			t.Fatalf("mask(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVaultOverlayAndWriteStrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	t.Setenv("JSON_STORE_PATH", path)
	old := dataStore
	dataStore = NewJSONStore()
	defer func() {
		dataStore = old
		vaultLockSession("vault-user")
	}()

	id1 := webAccountID("qt", "13800138001")
	id2 := webAccountID("qt", "student@qq.com")
	blob := sampleVaultBlob(t)
	raw := map[string]any{
		"Return":       true,
		"mode":         "qt",
		"name":         "小明",
		"school":       "测试中学",
		"grade":        "高二",
		"account_id":   id1,
		"account_hint": maskVaultAccount("13800138001"),
		"vaults":       map[string]any{id1: blob, id2: blob},
		"bound_accounts": map[string]any{
			id2: map[string]any{
				"mode": "qt", "name": "小红", "account_hint": maskVaultAccount("student@qq.com"),
				"account_id": id2,
			},
		},
	}
	dataStore.WriteUser("vault-user", raw)

	// 即便读到的数据里有历史残留明文，叠加层也必须剥离。
	residual := map[string]any{
		"mode": "qt", "zh": "13800138001", "pw": "old-password", "token": "old-token",
		"account_id": id1, "vaults": map[string]any{id1: blob},
		"bound_accounts": map[string]any{id2: map[string]any{"zh": "student@qq.com", "pw": "leak-password"}},
	}
	overlaid := vaultApplyOverlay("vault-locked-other", residual)
	if asString(overlaid["zh"]) != "" || asString(overlaid["pw"]) != "" || asString(overlaid["token"]) != "" {
		t.Fatalf("overlay leaked residual secrets: %#v", overlaid)
	}
	if arch := asMap(asMap(overlaid["bound_accounts"])[id2]); asString(arch["zh"]) != "" || asString(arch["pw"]) != "" {
		t.Fatalf("overlay leaked archive secrets: %#v", arch)
	}

	locked := opView("vault-user")
	if locked["vault_locked"] != true || locked["vault_enabled"] != true {
		t.Fatalf("expected locked profile, got %#v", locked)
	}
	if asString(locked["zh"]) != "" || asString(locked["pw"]) != "" || asString(locked["token"]) != "" {
		t.Fatalf("locked profile leaked secrets: %#v", locked)
	}
	if webProfileAccount(locked) != "138****8001" {
		t.Fatalf("locked display account = %q", webProfileAccount(locked))
	}
	if arch := asMap(asMap(locked["bound_accounts"])[id2]); asString(arch["zh"]) != "" || asString(arch["pw"]) != "" {
		t.Fatalf("locked archive leaked secrets: %#v", arch)
	}

	vaultSetSession("vault-user", map[string]vaultCred{
		id1: {Zh: "13800138001", Pw: "real-pass-1"},
		id2: {Zh: "student@qq.com", Pw: "real-pass-2"},
	}, "token-1")
	unlocked := opView("vault-user")
	if unlocked["vault_locked"] == true || asString(unlocked["zh"]) != "13800138001" ||
		asString(unlocked["pw"]) != "real-pass-1" || asString(unlocked["token"]) != "token-1" {
		t.Fatalf("unlocked overlay wrong: %#v", unlocked)
	}
	if arch := asMap(asMap(unlocked["bound_accounts"])[id2]); asString(arch["zh"]) != "student@qq.com" || asString(arch["pw"]) != "real-pass-2" {
		t.Fatalf("unlocked archive overlay wrong: %#v", arch)
	}

	// 模拟 relogin 写入新 token：内存态更新，磁盘不能出现 token。
	opWrite("vault-user", map[string]any{"token": "token-new", "name": "小明2"})
	stored := dataStore.ViewUser("vault-user")
	if asString(stored["token"]) != "" {
		t.Fatalf("token must not be persisted for vault user: %#v", stored)
	}
	if got := asString(opView("vault-user")["token"]); got != "token-new" {
		t.Fatalf("memory token not updated: %q", got)
	}
	// 模拟绑定写入明文凭据：落盘前必须剥离。
	opWrite("vault-user", map[string]any{
		"token": "token-bind", "name": "小明2",
		"zh": "13800138001", "pw": "plain-bind-pass",
	})
	stored = dataStore.ViewUser("vault-user")
	if asString(stored["zh"]) != "" || asString(stored["pw"]) != "" || asString(stored["token"]) != "" {
		t.Fatalf("plaintext persisted for vault user: %#v", stored)
	}
	fileRaw, _ := os.ReadFile(path)
	for _, secret := range []string{"real-pass-1", "real-pass-2", "plain-bind-pass", "token-new", "token-bind", "leak-password"} {
		if strings.Contains(string(fileRaw), secret) {
			t.Fatalf("data.json leaked secret %q", secret)
		}
	}
}

func TestVaultUnlockLockHandlers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	t.Setenv("JSON_STORE_PATH", path)
	oldStore := dataStore
	dataStore = NewJSONStore()
	defer func() {
		dataStore = oldStore
		vaultLockSession("oauth_vaulttest")
	}()
	oldSecret := sessionSecret
	sessionSecret = []byte("test-session-secret")
	defer func() { sessionSecret = oldSecret }()

	uid := "oauth_vaulttest"
	id1 := webAccountID("qt", "13800138001")
	id2 := webAccountID("qt", "student@qq.com")
	blob := sampleVaultBlob(t)
	dataStore.WriteUser(uid, map[string]any{
		"mode": "qt", "name": "小明", "account_id": id1,
		"account_hint": maskVaultAccount("13800138001"),
		"vaults":       map[string]any{id1: blob, id2: blob},
		"bound_accounts": map[string]any{
			id2: map[string]any{"mode": "qt", "name": "小红", "account_id": id2, "account_hint": maskVaultAccount("student@qq.com")},
		},
	})
	cookie := sessionCookieName + "=" + encodeSession(uid)

	// status：启用且锁定，返回全部账号密文
	req := httptest.NewRequest("GET", "/sbapi/vault", nil)
	req.Header.Set("Cookie", cookie)
	rec := httptest.NewRecorder()
	handleWebVaultStatus(rec, req)
	var status map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status["ok"] != true || status["enabled"] != true || status["locked"] != true {
		t.Fatalf("vault status = %#v", status)
	}
	if accs := asSlice(status["accounts"]); len(accs) != 2 {
		t.Fatalf("vault accounts = %d, want 2", len(accs))
	}

	// unlock：提交浏览器解密后的凭据
	body, _ := json.Marshal(map[string]any{"accounts": map[string]any{
		id1: map[string]string{"zh": "13800138001", "pw": "pass-1"},
		id2: map[string]string{"zh": "student@qq.com", "pw": "pass-2"},
	}})
	req = httptest.NewRequest("POST", "/sbapi/vault/unlock", bytes.NewReader(body))
	req.Header.Set("Cookie", cookie)
	rec = httptest.NewRecorder()
	handleWebVaultUnlock(rec, req)
	var unlock map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &unlock)
	if unlock["ok"] != true {
		t.Fatalf("unlock failed: %#v (%s)", unlock, rec.Body.String())
	}
	if got := asString(opView(uid)["pw"]); got != "pass-1" {
		t.Fatalf("overlay after unlock pw = %q", got)
	}

	// 锁定后立即回到未解锁态
	req = httptest.NewRequest("POST", "/sbapi/vault/lock", nil)
	req.Header.Set("Cookie", cookie)
	rec = httptest.NewRecorder()
	handleWebVaultLock(rec, req)
	if got := opView(uid); got["vault_locked"] != true || asString(got["pw"]) != "" {
		t.Fatalf("profile should be locked after lock: %#v", got)
	}
	// 不完整凭据不能解锁
	body, _ = json.Marshal(map[string]any{"accounts": map[string]any{
		id1: map[string]string{"zh": "13800138001", "pw": "pass-1"},
	}})
	req = httptest.NewRequest("POST", "/sbapi/vault/unlock", bytes.NewReader(body))
	req.Header.Set("Cookie", cookie)
	rec = httptest.NewRecorder()
	handleWebVaultUnlock(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("partial creds should fail: %s", rec.Body.String())
	}
}

func TestLegacyGuestCredentialHeaderRejected(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Guest-Cred", base64.StdEncoding.EncodeToString([]byte(`{"a":"13800138000","p":"secret"}`)))
	if _, ok := webGuestFromRequest(req); ok {
		t.Fatal("旧版携带账号密码的访客请求头不应再被接受")
	}
	req.Header.Set(guestTokenHeader, "guest-token-1")
	uid, ok := webGuestFromRequest(req)
	if !ok || !isGuestUserKey(uid) {
		t.Fatalf("token header rejected: %q %v", uid, ok)
	}
	defer opDelete(uid)
	stored := opView(uid)
	if asString(stored["token"]) != "guest-token-1" || asString(stored["zh"]) != "" || asString(stored["pw"]) != "" {
		t.Fatalf("guest token profile unexpected: %#v", stored)
	}
}
