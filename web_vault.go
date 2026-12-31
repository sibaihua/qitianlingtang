package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

// 零知识凭据库（vault）：
// 七天学堂账号密码由浏览器用用户的主密码（PBKDF2-SHA256 + AES-256-GCM）加密后上传，
// 服务器只保存密文与 KDF 参数，不知道主密码，因此无法从磁盘/备份还原账号密码。
// 为了替用户请求七天学堂，用户解锁后浏览器会在本机解密密文并把凭据提交给服务端内存，
// 解锁态只存在于进程内存（不落盘、重启或锁定即失效）。
const (
	vaultDefaultKDF   = "PBKDF2-SHA256"
	vaultMinIter      = 100000
	vaultMaxIter      = 2000000
	vaultIdleTTL      = 2 * time.Hour
	vaultMaxBodyBytes = 1 << 20
)

type vaultCred struct {
	Zh string `json:"zh"`
	Pw string `json:"pw"`
}

type vaultSession struct {
	creds    map[string]vaultCred
	token    string
	lastUsed time.Time
}

var (
	vaultMu       sync.Mutex
	vaultSessions = map[string]*vaultSession{}
)

// ---------- 基础判断 ----------

func vaultEnabled(profile map[string]any) bool {
	return len(asMap(profile["vaults"])) > 0
}

func vaultLocked(profile map[string]any) bool {
	return profile != nil && profile["vault_locked"] == true
}

func vaultCurrentAccountID(profile map[string]any) string {
	if id := strings.TrimSpace(asString(profile["account_id"])); id != "" {
		return id
	}
	mode := strings.TrimSpace(asString(profile["mode"]))
	if mode == "" {
		return ""
	}
	return webAccountID(mode, asString(profile["zh"]))
}

// maskVaultAccount 生成用于界面展示的脱敏账号（如 138****8000 / ab***@qq.com）。
func maskVaultAccount(account string) string {
	account = strings.TrimSpace(account)
	if account == "" {
		return ""
	}
	if i := strings.Index(account, "@"); i > 0 {
		local := account[:i]
		if len(local) <= 2 {
			return "***" + account[i:]
		}
		return local[:2] + "***" + account[i:]
	}
	runes := []rune(account)
	if len(runes) >= 7 {
		return string(runes[:3]) + "****" + string(runes[len(runes)-4:])
	}
	if len(runes) >= 3 {
		return string(runes[:1]) + "***"
	}
	return "***"
}

// vaultNormalizeBlob 校验浏览器上传的密文结构，并返回可安全落盘的标准 map。
func vaultNormalizeBlob(raw any) (map[string]any, bool) {
	m := asMap(raw)
	if len(m) == 0 {
		return nil, false
	}
	if asInt(m["v"]) != 1 {
		return nil, false
	}
	if strings.ToUpper(strings.TrimSpace(asString(m["kdf"]))) != vaultDefaultKDF {
		return nil, false
	}
	iter := asInt(m["iter"])
	if iter < vaultMinIter || iter > vaultMaxIter {
		return nil, false
	}
	salt := strings.TrimSpace(asString(m["salt"]))
	nonce := strings.TrimSpace(asString(m["nonce"]))
	ct := strings.TrimSpace(asString(m["ct"]))
	saltRaw, err1 := base64.StdEncoding.DecodeString(salt)
	nonceRaw, err2 := base64.StdEncoding.DecodeString(nonce)
	ctRaw, err3 := base64.StdEncoding.DecodeString(ct)
	if err1 != nil || err2 != nil || err3 != nil {
		return nil, false
	}
	if len(saltRaw) < 8 || len(saltRaw) > 64 || len(nonceRaw) != 12 || len(ctRaw) < 16 || len(ctRaw) > 8192 {
		return nil, false
	}
	return map[string]any{
		"v":     1,
		"kdf":   vaultDefaultKDF,
		"iter":  iter,
		"salt":  salt,
		"nonce": nonce,
		"ct":    ct,
	}, true
}

// ---------- 进程内解锁态 ----------

func vaultSetSession(userID string, creds map[string]vaultCred, token string) {
	if userID == "" {
		return
	}
	copied := make(map[string]vaultCred, len(creds))
	for k, v := range creds {
		copied[k] = v
	}
	vaultMu.Lock()
	vaultSessions[userID] = &vaultSession{creds: copied, token: strings.TrimSpace(token), lastUsed: time.Now()}
	vaultMu.Unlock()
}

func vaultBindSession(userID, accountID string, cred vaultCred, token string) {
	if userID == "" || accountID == "" {
		return
	}
	vaultMu.Lock()
	defer vaultMu.Unlock()
	s := vaultSessions[userID]
	if s == nil {
		s = &vaultSession{creds: map[string]vaultCred{}}
		vaultSessions[userID] = s
	}
	s.creds[accountID] = cred
	s.token = strings.TrimSpace(token)
	s.lastUsed = time.Now()
}

func vaultSnapshot(userID string) (map[string]vaultCred, string, bool) {
	vaultMu.Lock()
	defer vaultMu.Unlock()
	s := vaultSessions[userID]
	if s == nil {
		return nil, "", false
	}
	if time.Since(s.lastUsed) > vaultIdleTTL {
		delete(vaultSessions, userID)
		return nil, "", false
	}
	s.lastUsed = time.Now()
	copied := make(map[string]vaultCred, len(s.creds))
	for k, v := range s.creds {
		copied[k] = v
	}
	return copied, s.token, true
}

func vaultCaptureToken(userID, token string) {
	token = strings.TrimSpace(token)
	if userID == "" || token == "" {
		return
	}
	vaultMu.Lock()
	if s := vaultSessions[userID]; s != nil {
		s.token = token
		s.lastUsed = time.Now()
	}
	vaultMu.Unlock()
}

func vaultClearToken(userID string) {
	vaultMu.Lock()
	if s := vaultSessions[userID]; s != nil {
		s.token = ""
		s.lastUsed = time.Now()
	}
	vaultMu.Unlock()
}

func vaultRemoveAccount(userID, accountID string) {
	vaultMu.Lock()
	if s := vaultSessions[userID]; s != nil {
		delete(s.creds, accountID)
		s.token = ""
		s.lastUsed = time.Now()
	}
	vaultMu.Unlock()
}

func vaultLockSession(userID string) {
	if userID == "" {
		return
	}
	vaultMu.Lock()
	delete(vaultSessions, userID)
	vaultMu.Unlock()
}

// ---------- 读取叠加 / 写入剥离 ----------

// vaultApplyOverlay 把内存中的解锁凭据叠加到用户资料上；未解锁时仅保留脱敏信息。
func vaultApplyOverlay(userID string, out map[string]any) map[string]any {
	if out == nil || !vaultEnabled(out) {
		return out
	}
	curID := vaultCurrentAccountID(out)
	out["vault_enabled"] = true
	// 无论磁盘上是否有历史残留，vault 账号的敏感字段一律以内存解锁态为准。
	delete(out, "zh")
	delete(out, "pw")
	delete(out, "token")
	if archives, ok := out["bound_accounts"].(map[string]any); ok {
		for _, raw := range archives {
			snap, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			delete(snap, "zh")
			delete(snap, "pw")
			delete(snap, "token")
		}
	}
	creds, token, unlocked := vaultSnapshot(userID)
	if !unlocked {
		out["vault_locked"] = true
		return out
	}
	out["vault_locked"] = false
	if c, ok := creds[curID]; ok && c.Zh != "" {
		out["zh"] = c.Zh
		out["pw"] = c.Pw
		if token != "" {
			out["token"] = token
		}
	}
	if archives, ok := out["bound_accounts"].(map[string]any); ok {
		for key, raw := range archives {
			snap, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if c, ok := creds[key]; ok && c.Zh != "" {
				snap["zh"] = c.Zh
				snap["pw"] = c.Pw
			}
		}
	}
	return out
}

func vaultIDsForUserWrite(userKey string, data map[string]any) map[string]bool {
	ids := map[string]bool{}
	if stored := dataStore.ViewUser(userKey); stored != nil {
		for id := range asMap(stored["vaults"]) {
			ids[id] = true
		}
	}
	for id := range asMap(data["vaults"]) {
		ids[id] = true
	}
	return ids
}

func vaultStoredCurrentID(userKey string) string {
	stored := dataStore.ViewUser(userKey)
	if stored == nil {
		return ""
	}
	if id := strings.TrimSpace(asString(stored["account_id"])); id != "" {
		return id
	}
	mode := strings.TrimSpace(asString(stored["mode"]))
	if mode == "" {
		return ""
	}
	return webAccountID(mode, asString(stored["zh"]))
}

// vaultHandleWrite 在落盘前把登录 token 保留到内存解锁态（vault 账号的 token 不落盘）。
func vaultHandleWrite(userKey string, data map[string]any) {
	if isGuestUserKey(userKey) || data == nil {
		return
	}
	token := strings.TrimSpace(asString(data["token"]))
	if token == "" {
		return
	}
	if len(vaultIDsForUserWrite(userKey, data)) == 0 {
		return
	}
	vaultCaptureToken(userKey, token)
}

// ---------- 接口 ----------

func webVaultAccounts(profile map[string]any) []map[string]any {
	vaults := asMap(profile["vaults"])
	out := make([]map[string]any, 0, len(vaults))
	if len(vaults) == 0 {
		return out
	}
	curID := vaultCurrentAccountID(profile)
	if v, ok := vaults[curID]; ok {
		out = append(out, map[string]any{
			"id":      curID,
			"mode":    asString(profile["mode"]),
			"label":   defaultString(modeLabels[asString(profile["mode"])], "七天学堂"),
			"hint":    asString(profile["account_hint"]),
			"name":    asString(profile["name"]),
			"school":  asString(profile["school"]),
			"grade":   asString(profile["grade"]),
			"current": true,
			"vault":   v,
		})
	}
	archives := archiveMap(profile)
	for _, key := range sortedArchiveKeys(vaults) {
		if key == curID {
			continue
		}
		v, ok := vaults[key]
		if !ok {
			continue
		}
		snap := asMap(archives[key])
		mode := defaultString(asString(snap["mode"]), "qt")
		out = append(out, map[string]any{
			"id":      key,
			"mode":    mode,
			"label":   defaultString(modeLabels[mode], mode),
			"hint":    asString(snap["account_hint"]),
			"name":    asString(snap["name"]),
			"school":  asString(snap["school"]),
			"grade":   asString(snap["grade"]),
			"current": false,
			"vault":   v,
		})
	}
	return out
}

// handleWebVaultStatus 返回凭据库状态与各账号的密文（供浏览器用主密码在本地解密）。
func handleWebVaultStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "msg": "仅支持 GET 请求"})
		return
	}
	userID, ok := webRequireLogin(w, r)
	if !ok {
		return
	}
	if isGuestUserKey(userID) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": false, "locked": false, "accounts": []any{}})
		return
	}
	profile := opView(userID)
	if !vaultEnabled(profile) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": false, "locked": false, "accounts": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"enabled":  true,
		"locked":   vaultLocked(profile),
		"accounts": webVaultAccounts(profile),
	})
}

// handleWebVaultUnlock 接收浏览器在本机解密后提交的凭据，只保留在服务端内存中。
func handleWebVaultUnlock(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "msg": "仅支持 POST 请求"})
		return
	}
	userID, ok := webRequireLogin(w, r)
	if !ok {
		return
	}
	if isGuestUserKey(userID) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "访客模式无需解锁凭据库"})
		return
	}
	var req struct {
		Accounts map[string]vaultCred `json:"accounts"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, vaultMaxBodyBytes)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "请求体解析失败"})
		return
	}
	profile := opView(userID)
	vaults := asMap(profile["vaults"])
	if len(vaults) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "尚未开启零知识保护"})
		return
	}
	if len(req.Accounts) != len(vaults) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "凭据数量与已保存的账号不一致"})
		return
	}
	creds := make(map[string]vaultCred, len(vaults))
	for id := range vaults {
		c, exists := req.Accounts[id]
		if !exists {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "凭据不完整，请重新解锁"})
			return
		}
		c.Zh = strings.TrimSpace(c.Zh)
		c.Pw = strings.TrimSpace(c.Pw)
		if c.Zh == "" || c.Pw == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "解密出的账号或密码为空"})
			return
		}
		creds[id] = c
	}
	vaultSetSession(userID, creds, "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "accounts": webAccountSummaries(opView(userID))})
}

// handleWebVaultLock 立即清除内存中的解锁凭据。
func handleWebVaultLock(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "msg": "仅支持 POST 请求"})
		return
	}
	userID, ok := webRequireLogin(w, r)
	if !ok {
		return
	}
	if !isGuestUserKey(userID) {
		vaultLockSession(userID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleWebVaultEnable 把旧版（服务端密钥加密）凭据升级为浏览器主密码加密的零知识存储。
// 请求中的明文账号密码仅用于向七天学堂验证一次，验证后立即丢弃，只落盘密文。
func handleWebVaultEnable(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "msg": "仅支持 POST 请求"})
		return
	}
	userID, ok := webRequireLogin(w, r)
	if !ok {
		return
	}
	if isGuestUserKey(userID) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "访客模式凭据只保存在本机浏览器，无需开启"})
		return
	}
	var req struct {
		Items []struct {
			ID       string         `json:"id"`
			Account  string         `json:"account"`
			Password string         `json:"password"`
			Vault    map[string]any `json:"vault"`
		} `json:"items"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, vaultMaxBodyBytes)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "请求体解析失败"})
		return
	}
	profile := opView(userID)
	if vaultEnabled(profile) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "已经开启零知识保护"})
		return
	}
	if asString(profile["mode"]) != "qt" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "请先绑定七天学堂账号"})
		return
	}
	curAcc := strings.TrimSpace(asString(profile["zh"]))
	if curAcc == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "请先解锁或重新绑定账号"})
		return
	}
	curID := webAccountID("qt", curAcc)
	expected := map[string]string{curID: curAcc}
	archives := archiveMap(profile)
	for key, raw := range archives {
		snap := asMap(raw)
		acc := strings.TrimSpace(asString(snap["zh"]))
		if acc != "" {
			expected[key] = acc
		}
	}
	if len(req.Items) == 0 || len(req.Items) != len(expected) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "请为每个已保存账号输入七天学堂密码后重试"})
		return
	}

	type verifiedItem struct {
		ID       string
		Account  string
		Password string
		Vault    map[string]any
	}
	seen := map[string]bool{}
	verified := make([]verifiedItem, 0, len(req.Items))
	ctx := webNewContext(userID, "")
	var curLogin map[string]any
	for _, item := range req.Items {
		id := strings.TrimSpace(item.ID)
		acc := strings.TrimSpace(item.Account)
		pw := strings.TrimSpace(item.Password)
		expAcc, exists := expected[id]
		if !exists || seen[id] {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "账号信息不匹配，请刷新页面后重试"})
			return
		}
		if !strings.EqualFold(acc, strings.TrimSpace(expAcc)) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "账号与输入不一致，请刷新页面后重试"})
			return
		}
		blob, valid := vaultNormalizeBlob(item.Vault)
		if !valid {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "加密数据格式无效，请刷新页面后重试"})
			return
		}
		if pw == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "请为账号 " + expAcc + " 输入七天学堂密码"})
			return
		}
		res := qtStudentLoginWithContext(ctx, expAcc, pw)
		if res["isSuccess"] != true {
			msg := guestLoginError(asString(res["msg"]))
			if msg == "" {
				msg = "账号或密码错误"
			}
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "账号 " + expAcc + " 验证失败：" + msg})
			return
		}
		seen[id] = true
		verified = append(verified, verifiedItem{ID: id, Account: acc, Password: pw, Vault: blob})
		if id == curID {
			curLogin = res
		}
	}

	creds := make(map[string]vaultCred, len(verified))
	vaults := make(map[string]any, len(verified))
	for _, it := range verified {
		creds[it.ID] = vaultCred{Zh: it.Account, Pw: it.Password}
		vaults[it.ID] = it.Vault
	}
	newArchives := make(map[string]any, len(archives))
	for key, raw := range archives {
		snap := cloneMapShallow(asMap(raw))
		acc := strings.TrimSpace(asString(snap["zh"]))
		delete(snap, "zh")
		delete(snap, "pw")
		delete(snap, "token")
		snap["account_id"] = key
		snap["account_hint"] = maskVaultAccount(acc)
		newArchives[key] = snap
	}

	next := make(map[string]any, len(profile))
	for k, v := range profile {
		switch k {
		case "Return", "vault_locked", "vault_enabled", "zh", "pw", "token":
			continue
		}
		next[k] = v
	}
	if curLogin != nil {
		if v := asString(curLogin["token"]); v != "" {
			next["token"] = v
		}
		if v := asString(curLogin["name"]); v != "" {
			next["name"] = v
		}
		if v := asString(curLogin["school"]); v != "" {
			next["school"] = v
		}
		if v := asString(curLogin["grade"]); v != "" {
			next["grade"] = v
		}
	}
	next["mode"] = "qt"
	next["vaults"] = vaults
	next["account_id"] = curID
	next["account_hint"] = maskVaultAccount(curAcc)
	next["bound_accounts"] = newArchives

	// JSON 存储按字段合并写入，先删除旧记录再写回，确保旧的明文/服务端密文被彻底清除。
	opDelete(userID)
	vaultSetSession(userID, creds, asString(next["token"]))
	opWrite(userID, next)

	now := opView(userID)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"enabled":  true,
		"locked":   false,
		"accounts": webAccountSummaries(now),
	})
}
