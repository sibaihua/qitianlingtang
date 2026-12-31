package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
)

// 访客模式（直连登录）：
// 浏览器直接向七天学堂官方接口（szone-my.7net.cc/login）提交账号密码并拿到短期 token，
// 本站服务器只接收该 token（X-Guest-Token 请求头），从不接触访客的账号密码；
// 访客资料只保存在进程内临时存储（guestStore），不写入 data.json / 数据库。
const (
	guestTokenHeader      = "X-Guest-Token"
	guestTokenExpiredText = "访客登录状态已过期，请重新登录"
	guestTokenMaxLength   = 4096
)

func decodeGuestToken(r *http.Request) (string, bool) {
	token := strings.TrimSpace(r.Header.Get(guestTokenHeader))
	if token == "" || len(token) > guestTokenMaxLength {
		return "", false
	}
	if strings.ContainsAny(token, "\r\n\t ") {
		return "", false
	}
	return token, true
}

// guestTokenUserID 以 token 的哈希作为访客内存标识，不同 token 不会命中彼此的临时记录。
func guestTokenUserID(token string) string {
	sum := sha256.Sum256([]byte("qt-token\x00" + token))
	return guestUserPrefix + hex.EncodeToString(sum[:12])
}

// webGuestFromRequest 解析请求头中的访客 token，并把短期状态写入进程内临时记录（不落盘）。
func webGuestFromRequest(r *http.Request) (string, bool) {
	token, ok := decodeGuestToken(r)
	if !ok {
		return "", false
	}
	uid := guestTokenUserID(token)
	guestTouch(uid)
	guestStore.WriteUser(uid, map[string]any{
		"Return":      true,
		"mode":        "qt",
		"token":       token,
		"guest_token": true,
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

// guestProfile 用访客内存记录中的 token 获取七天学堂资料。
func guestProfile(uid string) (name, school, grade, account, errMsg string) {
	profile := opView(uid)
	account = asString(profile["zh"])
	h := newCommandHandler(NewWebChatSender())
	h.userdata = profile
	ctx := webNewContext(uid, "")
	_, info, err := h.qtLoadUserInfoWithRelogin(ctx)
	if err != "" {
		if profile["guest_token"] == true {
			return "", "", "", "", guestTokenExpiredText
		}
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
