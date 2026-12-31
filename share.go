package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

type shareCreateRequest struct {
	GUID        string `json:"guid"`
	HidePrivacy bool   `json:"hide_privacy"`
	HideCards   bool   `json:"hide_cards"`
	HideRank    bool   `json:"hide_rank"`
}

const shareTimeLayout = "2006-01-02 15:04"

// webAuthHandlerQuiet 与 webAuthHandler 相同，但校验失败时不写响应，便于在并发协程里各自创建独立 handler。
func webAuthHandlerQuiet(userID string) (*CommandHandler, *MessageContext, bool) {
	ctx := webNewContext(userID, "")
	ctx.Ctx = nil
	h := newCommandHandler(NewWebChatSender())
	if ok, _ := h.requireAuth(ctx); !ok {
		return nil, nil, false
	}
	return h, ctx, true
}

// shareDetailSubjects 返回 detail["subjects"] 的科目列表。
// webBuildExamDetail 生成的是 []map[string]any，JSON 往返后可能变成 []any，这里统一处理。
func shareDetailSubjects(detail map[string]any) []map[string]any {
	switch list := detail["subjects"].(type) {
	case []map[string]any:
		return list
	case []any:
		out := make([]map[string]any, 0, len(list))
		for _, raw := range list {
			if item := asMap(raw); len(item) > 0 {
				out = append(out, item)
			}
		}
		return out
	}
	return nil
}

// webBuildShareSnapshot 组装分享快照。用户选择隐藏的内容会在这里直接丢弃，绝不写入分享记录。
func webBuildShareSnapshot(detail map[string]any, details map[string]map[string]any, meta map[string]any, hidePrivacy, hideCards, hideRank bool) map[string]any {
	safeMeta := map[string]any{}
	if hidePrivacy {
		delete(detail, "student")
	} else {
		if v := asString(meta["student"]); v != "" {
			safeMeta["student"] = v
			detail["student"] = v
		}
		if v := asString(meta["school"]); v != "" {
			safeMeta["school"] = v
		}
		if v := asString(meta["grade"]); v != "" {
			safeMeta["grade"] = v
		}
	}
	if hideRank {
		delete(detail, "total_grade_percentile")
		delete(detail, "total_school_total")
		delete(detail, "total_rank_start")
		delete(detail, "total_rank_end")
		delete(detail, "participant_count")
		for _, item := range shareDetailSubjects(detail) {
			delete(item, "grade_percentile")
		}
	}
	if hideCards {
		// 答题卡已隐藏时，科目卡片不再标注“含答题卡原图”。
		for _, item := range shareDetailSubjects(detail) {
			item["has_card"] = false
		}
	}

	outDetails := make(map[string]any, len(details))
	for km, payload := range details {
		shareDetail := make(map[string]any, len(payload))
		for k, v := range payload {
			shareDetail[k] = v
		}
		// 顶层 exam 与 detail.exam 重复，分享里只保留一份。
		delete(shareDetail, "exam")
		if subj, ok := shareDetail["subject"].(map[string]any); ok {
			if hideRank {
				delete(subj, "grade_percentile")
				delete(subj, "school_total")
				delete(subj, "rank_start")
				delete(subj, "rank_end")
			}
		}
		if essay, ok := shareDetail["essay"].(map[string]any); ok {
			if hidePrivacy {
				delete(essay, "unit")
			}
			if hideCards {
				delete(essay, "images")
			}
			if len(essay) == 0 {
				delete(shareDetail, "essay")
			}
		}
		if hideCards {
			delete(shareDetail, "cards")
			delete(shareDetail, "cards_orig")
			delete(shareDetail, "papers")
		}
		outDetails[km] = shareDetail
	}

	return map[string]any{
		"meta":     safeMeta,
		"detail":   detail,
		"subjects": outDetails,
	}
}

// handleWebShareCreate 为一场考试生成只读分享快照。需登录（OAuth 会话或访客凭据均可）。
func handleWebShareCreate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "msg": "仅支持 POST 请求"})
		return
	}
	userID, ok := webRequireLogin(w, r)
	if !ok {
		return
	}
	var req shareCreateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "请求参数解析失败"})
		return
	}
	guid := strings.TrimSpace(req.GUID)
	if guid == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "缺少考试标识"})
		return
	}
	h, ctx, ok := webAuthHandler(w, userID)
	if !ok {
		return
	}
	if asString(h.userdata["mode"]) != "qt" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "当前绑定平台不支持生成分享。"})
		return
	}

	exams, userInfo, errMsg := webLoadClaimedExamsCached(userID, h, ctx)
	if errMsg != "" {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "msg": strings.TrimPrefix(errMsg, "* 错误: ")})
		return
	}
	var target map[string]any
	for _, exam := range exams {
		if asString(exam["examGuid"]) == guid {
			target = exam
			break
		}
	}
	if target == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "msg": "未找到该考试，请刷新列表后重试。"})
		return
	}

	meta := map[string]any{
		"student": qtProfileStudentName(userInfo),
		"school":  defaultString(asString(userInfo["schoolName"]), asString(h.userdata["school"])),
		"grade":   qtProfileGrade(userInfo),
	}
	detail := webBuildExamDetail(userID, h, ctx, exams, userInfo, target)

	// 各科详情（答题卡 / 原卷 / 作文 / 分布）并行抓取；每科独立 handler，避免共享状态。
	subjectNames := make([]string, 0)
	if detail["detail_available"] == true {
		for _, s := range shareDetailSubjects(detail) {
			if qtTruthy(s["absent"]) {
				continue
			}
			if name := asString(s["name"]); name != "" {
				subjectNames = append(subjectNames, name)
			}
		}
	}
	subjectDetails := make(map[string]map[string]any, len(subjectNames))
	if len(subjectNames) > 0 {
		var mu sync.Mutex
		var wg sync.WaitGroup
		sem := make(chan struct{}, 3)
		for _, name := range subjectNames {
			km := name
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				sh, sctx, ok := webAuthHandlerQuiet(userID)
				if !ok {
					return
				}
				payload, msg := webBuildSubjectDetail(userID, sh, sctx, exams, target, km)
				if msg != "" || payload == nil {
					return
				}
				mu.Lock()
				subjectDetails[km] = payload
				mu.Unlock()
			}()
		}
		wg.Wait()
	}

	snapshot := webBuildShareSnapshot(detail, subjectDetails, meta, req.HidePrivacy, req.HideCards, req.HideRank)
	now := time.Now()
	rec := &shareRecord{
		ID:        newShareID(),
		CreatedAt: now,
		ExpiresAt: now.Add(shareTTL),
		Hide: map[string]bool{
			"privacy": req.HidePrivacy,
			"cards":   req.HideCards,
			"rank":    req.HideRank,
		},
		Data: snapshot,
	}
	shareStore.put(rec)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"id":         rec.ID,
		"path":       "/s/" + rec.ID,
		"expires_at": rec.ExpiresAt.Format(shareTimeLayout),
		"hide":       rec.Hide,
	})
}

// handleWebShareView 公开读取分享快照，不需要登录。
func handleWebShareView(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "缺少分享标识"})
		return
	}
	rec := shareStore.get(id)
	if rec == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "msg": "分享链接不存在或已过期"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"id":         rec.ID,
		"created_at": rec.CreatedAt.Format(shareTimeLayout),
		"expires_at": rec.ExpiresAt.Format(shareTimeLayout),
		"hide":       rec.Hide,
		"data":       rec.Data,
	})
}
