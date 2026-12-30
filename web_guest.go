package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
)

// 访客模式：访客不需要本平台账号，只需七天学堂账号。
// 账号密码只保存在浏览器 localStorage 中，每次请求通过 X-Guest-Cred 请求头（Base64 JSON）带到服务端；
// 服务端不落盘保存，仅在内存中换取并缓存七天学堂 token。
const guestCredHeader = "X-Guest-Cred"

type guestCredential struct {
	Account  string `json:"a"`
	Password string `json:"p"`
}

func decodeGuestCredential(r *http.Request) (guestCredential, bool) {
	raw := strings.TrimSpace(r.Header.Get(guestCredHeader))
	if raw == "" {
		return guestCredential{}, false
	}
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		data, err = base64.RawURLEncoding.DecodeString(strings.TrimRight(raw, "="))
		if err != nil {
			return guestCredential{}, false
		}
	}
	var cred guestCredential
	if err := json.Unmarshal(data, &cred); err != nil {
		return guestCredential{}, false
	}
	cred.Account = strings.TrimSpace(cred.Account)
	cred.Password = strings.TrimSpace(cred.Password)
	if cred.Account == "" || cred.Password == "" {
		return guestCredential{}, false
	}
	return cred, true
}

// guestUserID 以“账号 + 密码”的哈希作为访客内存标识：密码不同会得到不同的临时记录，
// 避免他人仅凭账号命中上一位访客缓存的 token。
func guestUserID(account, password string) string {
	sum := sha256.Sum256([]byte("qt\x00" + strings.ToLower(strings.TrimSpace(account)) + "\x00" + password))
	return guestUserPrefix + hex.EncodeToString(sum[:12])
}

// webGuestFromRequest 解析请求头中的访客凭据，并把账号写入进程内临时记录（不落盘）。
func webGuestFromRequest(r *http.Request) (string, bool) {
	cred, ok := decodeGuestCredential(r)
	if !ok {
		return "", false
	}
	uid := guestUserID(cred.Account, cred.Password)
	guestTouch(uid)
	guestStore.WriteUser(uid, map[string]any{
		"Return": true,
		"mode":   "qt",
		"zh":     cred.Account,
		"pw":     cred.Password,
	})
	return uid, true
}

// guestLoginError 把七天学堂返回的登录报错整理成适合访客模式展示的短提示。
func guestLoginError(msg string) string {
	msg = strings.TrimSpace(msg)
	msg = strings.TrimPrefix(msg, "* 错误: ")
	msg = strings.TrimPrefix(msg, "自动重登录失败: ")
	if strings.Contains(msg, "密码错误") {
		return "七天学堂账号或密码错误，请重新输入"
	}
	if strings.Contains(msg, "手机号格式不对") || strings.Contains(msg, "账号格式") {
		return "请输入正确的七天学堂账号（手机号或邮箱）"
	}
	if i := strings.Index(msg, "\n"); i >= 0 {
		msg = msg[:i]
	}
	return strings.TrimSpace(msg)
}

// guestProfile 用访客内存记录中的凭据换取七天学堂资料（token 失效时自动重新登录）。
func guestProfile(uid string) (name, school, grade, account, errMsg string) {
	profile := opView(uid)
	account = asString(profile["zh"])
	h := newCommandHandler(NewWebChatSender())
	h.userdata = profile
	ctx := webNewContext(uid, "")
	_, info, err := h.qtLoadUserInfoWithRelogin(ctx)
	if err != "" {
		return "", "", "", account, guestLoginError(err)
	}
	profile = opView(uid)
	name = defaultString(qtProfileStudentName(info), asString(profile["name"]))
	school = defaultString(asString(info["schoolName"]), asString(profile["school"]))
	grade = defaultString(asString(profile["grade"]), qtProfileGrade(info))
	return name, school, grade, account, ""
}

// guestPayload 生成前端认证接口统一使用的访客登录态响应。
func guestPayload(uid, name, school, grade, account string) map[string]any {
	return map[string]any{
		"ok":        true,
		"logged_in": true,
		"guest":     true,
		"user_id":   uid,
		"nickname":  name,
		"name":      name,
		"school":    school,
		"grade":     grade,
		"account":   account,
		"email":     "",
		"mode":      "qt",
		"bound":     true,
	}
}

// handleWebGuestLogin 校验七天学堂账号并进入访客模式；服务端不保存凭据。
func handleWebGuestLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "msg": "仅支持 POST 请求"})
		return
	}
	var req struct {
		Account  string `json:"account"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "请求体解析失败"})
		return
	}
	account := strings.TrimSpace(req.Account)
	password := strings.TrimSpace(req.Password)
	if account == "" || password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "请填写七天学堂账号和密码"})
		return
	}

	uid := guestUserID(account, password)
	ctx := webNewContext(uid, "")
	res := qtStudentLoginWithContext(ctx, account, password)
	if res["isSuccess"] != true {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "msg": defaultString(guestLoginError(asString(res["msg"])), "七天学堂账号或密码错误")})
		return
	}

	guestTouch(uid)
	guestStore.WriteUser(uid, map[string]any{
		"Return": true,
		"mode":   "qt",
		"zh":     account,
		"pw":     password,
		"token":  res["token"],
		"name":   res["name"],
		"school": res["school"],
		"grade":  res["grade"],
	})
	token := asString(res["token"])
	if info := asMap(res["userInfo"]); len(info) > 0 && token != "" {
		qtProfileCachePut(token, info)
	}
	writeJSON(w, http.StatusOK, guestPayload(uid, asString(res["name"]), asString(res["school"]), asString(res["grade"]), account))
}
