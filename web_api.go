package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// webLoadClaimedExamsCached 优先使用考试列表缓存（5 分钟），未命中时再拉取并写入缓存，
// 让考试详情、单科详情等接口不再重复翻页请求考试列表。
func webLoadClaimedExamsCached(userID string, h *CommandHandler, ctx *MessageContext) ([]map[string]any, map[string]any, string) {
	if cached := opViewQTStudentExamCache(userID); len(cached) > 0 {
		_, info, errMsg := h.qtLoadUserInfoWithRelogin(ctx)
		if errMsg != "" {
			return nil, nil, errMsg
		}
		return cached, info, ""
	}
	exams, userInfo, errMsg := h.qtFetchAllClaimedExams(ctx)
	if errMsg != "" {
		return nil, nil, errMsg
	}
	opWriteQTStudentExamCache(userID, exams, qtStudentExamCacheTTL)
	return exams, userInfo, ""
}

// ---------- 结构化接口：让前端像普通网页一样取数据，而不是模拟机器人对话 ----------

type webExamItem struct {
	GUID      string  `json:"guid"`
	Name      string  `json:"name"`
	Time      string  `json:"time"`
	Type      string  `json:"type"`
	Score     string  `json:"score"`
	ScoreNum  float64 `json:"score_num"`
	Grade     string  `json:"grade,omitempty"`
	ShortID   string  `json:"short_id"`
	Published bool    `json:"published"`
}

type webBindRequest struct {
	Platform string         `json:"platform"`
	Account  string         `json:"account"`
	Password string         `json:"password"`
	Vault    map[string]any `json:"vault"`
}

// platformAliases 把前端传来的平台标识收敛成 /绑定账号 使用的类型编号。
// Web 版仅支持七天学堂（七天网络），类型编号固定为 4。
var platformAliases = map[string]string{
	"4": "4", "qt": "4", "7net": "4", "qitian": "4", "qitianxuetang": "4", "seven": "4",
}

var platformLabels = map[string]string{
	"4": "七天学堂",
}

// modeOfPlatform：/绑定账号 的类型编号 → 存储里使用的 mode 值。
var modeOfPlatform = map[string]string{
	"4": "qt",
}

// modeLabels：存储 mode → 展示名（Web 版仅保留七天学堂）。
var modeLabels = map[string]string{
	"qt": "七天学堂",
}

// bindingFields 构成一次绑定所需的全部字段，存档与恢复都以它为准。
var bindingFields = []string{"mode", "zh", "pw", "token", "name", "school", "grade", "xuehao", "banji", "id", "exam", "account_id", "account_hint"}

// webProfileAccount 返回可展示的账号：解锁时为完整账号，锁定时退回脱敏账号。
func webProfileAccount(profile map[string]any) string {
	if zh := asString(profile["zh"]); zh != "" {
		return zh
	}
	return asString(profile["account_hint"])
}

func snapshotBinding(profile map[string]any) map[string]any {
	snap := map[string]any{}
	for _, k := range bindingFields {
		snap[k] = profile[k]
	}
	return snap
}

// applyBinding 把存档写回用户资料；存档里没有的字段显式置空，避免残留上一个平台的数据。
func applyBinding(profile map[string]any, snap map[string]any) map[string]any {
	for _, k := range bindingFields {
		if v, ok := snap[k]; ok && v != nil {
			profile[k] = v
		} else {
			profile[k] = nil
		}
	}
	return profile
}

func archiveMap(profile map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range asMap(profile["bound_accounts"]) {
		// 仅保留七天学堂的存档，旧版本里其它平台的存档不再展示与恢复。
		if asString(asMap(v)["mode"]) != "qt" && !strings.HasPrefix(k, "qt:") && k != "qt" {
			continue
		}
		out[k] = v
	}
	return out
}

// webRequireLogin 校验登录态（OAuth 会话或访客凭据）；未启用 OAuth 时退回默认用户。
func webRequireLogin(w http.ResponseWriter, r *http.Request) (string, bool) {
	uid := sessionUserID(r)
	if uid == "" {
		if gid, ok := webGuestFromRequest(r); ok {
			return gid, true
		}
	}
	if uid == "" && oauthCfg != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "msg": "请先登录"})
		return "", false
	}
	if uid == "" {
		uid = defaultString(os.Getenv("CLI_USER_ID"), "web-user")
	}
	return uid, true
}

func webNewContext(userID, content string) *MessageContext {
	seq := time.Now().UnixNano()
	return &MessageContext{
		Ctx:       nil,
		Body:      map[string]any{},
		Platform:  "web",
		Event:     "WEB_API",
		ID:        fmt.Sprintf("web-api-%d", seq),
		Timestamp: time.Now().Format(time.RFC3339),
		UserID:    userID,
		UserName:  userID,
		GuildID:   "web",
		ChannelID: "web",
		Seq:       fmt.Sprintf("%d", seq),
		Content:   normalizeContent(content),
	}
}

// webAuthHandler 校验登录并加载绑定资料。
func webAuthHandler(w http.ResponseWriter, userID string) (*CommandHandler, *MessageContext, bool) {
	ctx := webNewContext(userID, "")
	ctx.Ctx = nil
	h := newCommandHandler(NewWebChatSender())
	if ok, msg := h.requireAuth(ctx); !ok {
		profile := opView(userID)
		if profile["vault_locked"] == true {
			writeJSON(w, http.StatusLocked, map[string]any{
				"ok": false, "vault_locked": true, "msg": "凭据库已锁定，请输入主密码解锁",
			})
			return nil, nil, false
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok": false, "msg": strings.TrimPrefix(msg, "* 错误: "), "need_bind": true,
		})
		return nil, nil, false
	}
	return h, ctx, true
}

func examToWebItem(exam map[string]any, shortID string) webExamItem {
	scoreText := asString(exam["score"])
	num, _ := strconv.ParseFloat(strings.TrimSpace(scoreText), 64)
	return webExamItem{
		GUID:      asString(exam["examGuid"]),
		Name:      defaultString(asString(exam["examName"]), "未命名考试"),
		Time:      stringOrNA(exam["time"]),
		Type:      defaultString(asString(exam["type"]), "考试"),
		Score:     scoreText,
		ScoreNum:  num,
		ShortID:   shortID,
		Published: asString(exam["examPublishType"]) != "1",
	}
}

// handleWebExams 返回考试列表（按时间倒序），供网页直接渲染。
func handleWebExams(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	userID, ok := webRequireLogin(w, r)
	if !ok {
		return
	}
	h, ctx, ok := webAuthHandler(w, userID)
	if !ok {
		return
	}
	mode := asString(h.userdata["mode"])
	if mode != "qt" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "当前仅支持七天学堂账号，请在设置中重新绑定。"})
		return
	}

	exams, notes, userInfo, errMsg := h.qtLoadExamsWithAutoClaim(ctx)
	if errMsg != "" {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"ok": false, "msg": strings.TrimPrefix(errMsg, "* 错误: "),
		})
		return
	}

	shortIDs := buildQTExamShortIDs(exams)
	items := make([]webExamItem, 0, len(exams))
	for _, exam := range exams {
		items = append(items, examToWebItem(exam, shortIDs[asString(exam["examGuid"])]))
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Time == items[j].Time {
			return items[i].Name > items[j].Name
		}
		return items[i].Time > items[j].Time
	})
	// 补充总分等第（用于首页按等第绘制趋势），失败不影响列表本身。
	webAttachExamGrades(ctx, h, userID, items)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"exams":     items,
		"notes":     notes,
		"student":   defaultString(asString(userInfo["studentName"]), asString(userInfo["nickName"])),
		"school":    defaultString(asString(userInfo["schoolName"]), asString(h.userdata["school"])),
		"grade":     qtProfileGrade(userInfo),
		"total":     len(items),
		"synced_at": time.Now().Format("2006-01-02 15:04"),
	})
}

// handleWebUnclaimed 返回七天网络里尚未认领的考试（官方接口 getUnClaimExams）。
func handleWebUnclaimed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	userID, ok := webRequireLogin(w, r)
	if !ok {
		return
	}
	h, ctx, ok := webAuthHandler(w, userID)
	if !ok {
		return
	}
	if asString(h.userdata["mode"]) != "qt" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "仅七天网络支持认领考试"})
		return
	}
	res, _, errMsg := h.qtExecuteWithProfile(ctx, "get_unclaim_exams", func(token string, ui map[string]any) map[string]any {
		return qtGetUnClaimExamsWithContext(ctx, token, ui)
	})
	if errMsg != "" {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "msg": strings.TrimPrefix(errMsg, "* 错误: ")})
		return
	}
	type unclaimedItem struct {
		GUID       string   `json:"guid"`
		Name       string   `json:"name"`
		Time       string   `json:"time"`
		SchoolName string   `json:"school_name"`
		Candidates []string `json:"candidates"`
	}
	out := make([]unclaimedItem, 0)
	for _, item := range qtFlattenUnclaimedExams(res["data"]) {
		cands := make([]string, 0)
		for _, c := range asSlice(item["studentCodeList"]) {
			code := asString(c)
			if code != "" {
				cands = append(cands, code)
			}
		}
		out = append(out, unclaimedItem{
			GUID:       asString(item["examGuid"]),
			Name:       defaultString(asString(item["examName"]), "未命名考试"),
			Time:       stringOrNA(item["time"]),
			SchoolName: defaultString(asString(item["schoolName"]), ""),
			Candidates: cands,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": out, "total": len(out)})
}

// handleWebClaim 认领指定的未认领考试（官方接口 claimExam）。
func handleWebClaim(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "msg": "仅支持 POST 请求"})
		return
	}
	userID, ok := webRequireLogin(w, r)
	if !ok {
		return
	}
	var req struct {
		ExamGUID    string `json:"exam_guid"`
		StudentCode string `json:"student_code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "请求体解析失败"})
		return
	}
	req.ExamGUID = strings.TrimSpace(req.ExamGUID)
	req.StudentCode = strings.TrimSpace(req.StudentCode)
	if req.ExamGUID == "" || req.StudentCode == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "缺少考试标识或学号"})
		return
	}
	h, ctx, ok := webAuthHandler(w, userID)
	if !ok {
		return
	}
	if asString(h.userdata["mode"]) != "qt" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "仅七天网络支持认领考试"})
		return
	}
	res, _, errMsg := h.qtExecuteWithProfile(ctx, fmt.Sprintf("claim_exam:exam_guid=%s", req.ExamGUID),
		func(token string, ui map[string]any) map[string]any {
			return qtClaimExamWithContext(ctx, token, req.ExamGUID, req.StudentCode)
		})
	if errMsg != "" {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "msg": strings.TrimPrefix(errMsg, "* 错误: ")})
		return
	}
	if res["getSuccess"] != true {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"ok": false, "msg": defaultString(asString(res["msg"]), "认领失败"),
		})
		return
	}
	opDeleteQTStudentExamCache(userID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// webBuildExamDetail 计算单场考试详情 payload（调用方已完成登录、平台与考试校验）。
func webBuildExamDetail(userID string, h *CommandHandler, ctx *MessageContext, exams []map[string]any, userInfo map[string]any, target map[string]any) map[string]any {
	guid := asString(target["examGuid"])
	shortIDs := buildQTExamShortIDs(exams)

	subjectsRes, _, detailErr := h.qtExecuteWithProfile(ctx, "get_question_subjects", func(token string, ui map[string]any) map[string]any {
		return qtGetQuestionSubjectsWithContext(ctx, token, ui, target)
	})

	subjects := make([]map[string]any, 0)
	var subjectsData map[string]any
	if detailErr == "" && subjectsRes != nil && subjectsRes["getSuccess"] == true {
		subjectsData = asMap(subjectsRes["data"])
		for index, subject := range qtWebSubjects(subjectsData) {
			absent := qtTruthy(subject["absent"])
			grade := qtCleanGrade(asString(subject["grade"]))
			if grade == "" && !absent {
				grade = asString(subject["rating"])
			}
			item := map[string]any{
				"id":       fmt.Sprintf("%03d", index+1),
				"name":     stringOrNA(subject["km"]),
				"score":    stringOrNA(subject["myScore"]),
				"full":     stringOrNA(subject["fullScore"]),
				"grade":    grade,
				"absent":   absent,
				"has_card": asString(asMap(subject["question"])["asiresponse"]) != "",
			}
			if absent {
				item["score"] = "缺考"
				item["has_card"] = false
			}
			if p := qtGradePercentText(grade); p != "" {
				item["grade_percentile"] = p
			}
			if orig := asString(subject["originalScore"]); orig != "" && orig != asString(subject["myScore"]) {
				item["original_score"] = orig
				item["original_full"] = asString(subject["originalFullScore"])
			}
			subjects = append(subjects, item)
		}
	}

	payload := map[string]any{
		"ok":      true,
		"exam":    examToWebItem(target, shortIDs[guid]),
		"student": qtProfileStudentName(userInfo),
	}
	if len(subjects) > 0 {
		total := qtTotalSubject(subjectsData)
		payload["subjects"] = subjects
		payload["subject_total"] = total
		payload["detail_available"] = true
		if p := qtGradePercentText(asString(total["grade"])); p != "" {
			payload["total_grade_percentile"] = p
		}
		// 总分预估排名：与单科同口径，校内参考人数与等第来自 SubjectGrade(总分)。
		grade := qtCleanGrade(asString(total["grade"]))
		var totalCount int
		var statGrade string
		var totalOK bool
		_, _, _ = h.qtExecuteWithProfile(ctx, fmt.Sprintf("question_subject_grade:exam_guid=%s subject=总分", guid), func(token string, ui map[string]any) map[string]any {
			totalCount, statGrade, totalOK = qtFetchSubjectTotal(webNewContext(userID, ""), newSevenNetClient(token), ui, target, "总分", qtSubjectCount(subjectsData))
			return map[string]any{"getSuccess": true}
		})
		if grade == "" {
			grade = qtCleanGrade(statGrade)
		}
		if totalOK && totalCount > 0 {
			payload["total_school_total"] = totalCount
			if start, end, ok := qtEstimateRankRange(grade, totalCount); ok {
				payload["total_rank_start"] = start
				payload["total_rank_end"] = end
			}
		}
		info := asMap(subjectsData["exam_info"])
		if publishedAt := strings.ReplaceAll(strings.TrimSpace(asString(info["queryTime"])), "/", "-"); publishedAt != "" {
			payload["published_at"] = publishedAt
		}
		if count := asInt(info["studentCount"]); count > 0 {
			payload["participant_count"] = count
		}
		if qtTruthy(info["isUnion"]) {
			payload["is_union"] = true
			payload["union_notice"] = "等第及对应百分比为校内排名比例，并非联考排名比例。"
		} else {
			payload["is_union"] = false
		}
	} else {
		payload["subjects"] = []map[string]any{}
		payload["detail_available"] = false
		msg := "科目明细暂不可用"
		if detailErr != "" {
			msg = strings.TrimPrefix(detailErr, "* 错误: ")
		} else if asString(subjectsRes["msg"]) != "" {
			msg = asString(subjectsRes["msg"])
		}
		payload["detail_error"] = msg
	}
	return payload
}

// handleWebExamDetail 返回单场考试的科目明细；科目接口不可用时回退为总分概览。
func handleWebExamDetail(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	userID, ok := webRequireLogin(w, r)
	if !ok {
		return
	}
	guid := strings.TrimSpace(r.URL.Query().Get("guid"))
	if guid == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "缺少考试标识"})
		return
	}
	h, ctx, ok := webAuthHandler(w, userID)
	if !ok {
		return
	}
	if asString(h.userdata["mode"]) != "qt" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "当前绑定平台不支持该查询。"})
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

	writeJSON(w, http.StatusOK, webBuildExamDetail(userID, h, ctx, exams, userInfo, target))
}

// webAccountID 为“平台 + 账号”生成稳定的存档标识，使同一平台可以保存多个不同账号。
func webAccountID(mode, account string) string {
	mode = strings.TrimSpace(mode)
	account = strings.ToLower(strings.TrimSpace(account))
	if mode == "" {
		return ""
	}
	if account == "" {
		return mode
	}
	sum := sha256.Sum256([]byte(mode + "\x00" + account))
	return mode + ":" + hex.EncodeToString(sum[:6])
}

func sortedArchiveKeys(archives map[string]any) []string {
	keys := make([]string, 0, len(archives))
	for key := range archives {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sameAccountSnapshot(snap map[string]any, mode, account string) bool {
	return strings.EqualFold(strings.TrimSpace(asString(snap["mode"])), strings.TrimSpace(mode)) &&
		strings.EqualFold(strings.TrimSpace(asString(snap["zh"])), strings.TrimSpace(account))
}

// handleWebBind 绑定七天学堂账号。
// 凭据在浏览器用主密码加密后随请求上传（vault），服务端只验证一次登录、保存密文，不落盘明文。
func handleWebBind(w http.ResponseWriter, r *http.Request) {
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
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "访客模式凭据只保存在本机浏览器，无需在服务器绑定账号"})
		return
	}
	var req webBindRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, vaultMaxBodyBytes)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "请求体解析失败"})
		return
	}
	req.Account = strings.TrimSpace(req.Account)
	req.Password = strings.TrimSpace(req.Password)
	rawPlatform := strings.TrimSpace(defaultString(req.Platform, "4"))
	ptype, known := platformAliases[strings.ToLower(rawPlatform)]
	if !known {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok": false, "msg": "当前仅支持绑定七天学堂账号",
		})
		return
	}
	if req.Account == "" || req.Password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "请填写账号和密码"})
		return
	}
	blob, blobOK := vaultNormalizeBlob(req.Vault)
	if !blobOK {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok": false, "msg": "缺少主密码加密的凭据（请刷新页面后重试）",
		})
		return
	}

	before := opView(userID)
	if before["vault_locked"] == true {
		writeJSON(w, http.StatusLocked, map[string]any{
			"ok": false, "vault_locked": true, "msg": "凭据库已锁定，请输入主密码解锁",
		})
		return
	}
	// 已有旧版（服务端密钥加密）绑定时，不允许直接再绑新账号，避免旧凭据继续留在服务端可解密状态。
	oldVaultEnabled := vaultEnabled(before)
	oldMode := asString(before["mode"])
	if !oldVaultEnabled && (oldMode != "" || len(archiveMap(before)) > 0) {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok": false, "msg": "请先在设置中开启零知识保护，再绑定新的账号",
		})
		return
	}

	ctx := webNewContext(userID, "")
	res := qtStudentLoginWithContext(ctx, req.Account, req.Password)
	if res["isSuccess"] != true {
		msg := guestLoginError(asString(res["msg"]))
		if msg == "" {
			msg = "账号或密码错误"
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": msg})
		return
	}

	// 归档当前账号（支持同平台多账号切换）。
	archives := archiveMap(before)
	newID := webAccountID("qt", req.Account)
	if oldMode == "qt" {
		oldID := vaultCurrentAccountID(before)
		if oldID != "" {
			if oldAccount := webProfileAccount(before); oldAccount != "" {
				archives[oldID] = snapshotBinding(before)
			}
		}
	}
	// 新绑定的账号若此前已存在，去掉旧存档避免重复列出。
	for _, key := range sortedArchiveKeys(archives) {
		snap := asMap(archives[key])
		if key == newID || (oldMode != "" && sameAccountSnapshot(snap, "qt", req.Account)) {
			delete(archives, key)
		}
	}

	vaults := map[string]any{}
	for id, v := range asMap(before["vaults"]) {
		vaults[id] = v
	}
	vaults[newID] = blob

	after := map[string]any{}
	for k, v := range before {
		after[k] = v
	}
	after["mode"] = "qt"
	after["zh"] = req.Account
	after["pw"] = req.Password
	after["token"] = res["token"]
	after["name"] = res["name"]
	after["school"] = res["school"]
	after["grade"] = res["grade"]
	after["xuehao"] = nil
	after["banji"] = nil
	after["id"] = nil
	after["vaults"] = vaults
	after["account_id"] = newID
	after["account_hint"] = maskVaultAccount(req.Account)
	after["bound_accounts"] = archives
	delete(after, "Return")
	delete(after, "vault_locked")
	delete(after, "vault_enabled")

	// 新账号凭据只进内存解锁态；旧账号凭据在解锁时已在内存中。
	vaultBindSession(userID, newID, vaultCred{Zh: req.Account, Pw: req.Password}, asString(res["token"]))
	opWrite(userID, after)
	opDeleteQTStudentExamCache(userID)

	now := opView(userID)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"platform":       ptype,
		"mode":           asString(now["mode"]),
		"platform_label": platformLabels[ptype],
		"name":           asString(now["name"]),
		"school":         asString(now["school"]),
		"grade":          asString(now["grade"]),
		"account":        asString(now["zh"]),
		"saved_accounts": webAccountSummaries(now),
		"vault_enabled":  true,
		"message":        "绑定成功",
	})
}

// webAccountSummaries 列出当前绑定 + 已存档的账号（支持同平台多账号）。
func webAccountSummaries(profile map[string]any) []map[string]any {
	out := make([]map[string]any, 0)
	currentMode := asString(profile["mode"])
	currentAccount := asString(profile["zh"])
	if currentMode == "qt" {
		out = append(out, map[string]any{
			"id":      vaultCurrentAccountID(profile),
			"mode":    currentMode,
			"label":   defaultString(modeLabels[currentMode], currentMode),
			"account": webProfileAccount(profile),
			"name":    asString(profile["name"]),
			"school":  asString(profile["school"]),
			"current": true,
		})
	}
	archives := archiveMap(profile)
	for _, key := range sortedArchiveKeys(archives) {
		snap := asMap(archives[key])
		mode := defaultString(asString(snap["mode"]), key)
		if currentMode != "" && sameAccountSnapshot(snap, currentMode, currentAccount) {
			continue
		}
		out = append(out, map[string]any{
			"id":      key,
			"mode":    mode,
			"label":   defaultString(modeLabels[mode], mode),
			"account": defaultString(asString(snap["zh"]), asString(snap["account_hint"])),
			"name":    asString(snap["name"]),
			"school":  asString(snap["school"]),
			"current": false,
		})
	}
	return out
}

// handleWebSwitch 在已保存的多个账号之间切换（支持同平台多个账号），无需重新输入密码。
func handleWebSwitch(w http.ResponseWriter, r *http.Request) {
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
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "访客模式的账号保存在本机浏览器，请退出访客模式后重新登录"})
		return
	}
	var req struct {
		ID   string `json:"id"`
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "请求体解析失败"})
		return
	}
	req.ID = strings.TrimSpace(req.ID)
	req.Mode = strings.TrimSpace(req.Mode)
	if req.ID == "" && req.Mode == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "缺少目标账号"})
		return
	}

	profile := opView(userID)
	if profile["vault_locked"] == true {
		writeJSON(w, http.StatusLocked, map[string]any{
			"ok": false, "vault_locked": true, "msg": "凭据库已锁定，请输入主密码解锁",
		})
		return
	}
	currentMode := asString(profile["mode"])
	currentID := vaultCurrentAccountID(profile)
	if currentMode != "" && (req.ID == currentID || (req.ID == "" && req.Mode == currentMode)) {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "mode": currentMode, "label": defaultString(modeLabels[currentMode], currentMode),
			"name": asString(profile["name"]), "school": asString(profile["school"]),
			"account": webProfileAccount(profile), "accounts": webAccountSummaries(profile),
		})
		return
	}
	archives := archiveMap(profile)
	targetKey := ""
	if req.ID != "" {
		if _, exists := archives[req.ID]; exists {
			targetKey = req.ID
		}
	} else {
		if _, exists := archives[req.Mode]; exists {
			targetKey = req.Mode
		} else {
			for _, key := range sortedArchiveKeys(archives) {
				snap := asMap(archives[key])
				if asString(snap["mode"]) == req.Mode || key == req.Mode {
					targetKey = key
					break
				}
			}
		}
	}
	if targetKey == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "未找到该账号，请刷新后重试"})
		return
	}
	snap := asMap(archives[targetKey])
	if asString(snap["account_id"]) == "" {
		snap["account_id"] = targetKey
	}
	if asString(snap["account_hint"]) == "" {
		snap["account_hint"] = maskVaultAccount(asString(snap["zh"]))
	}
	if currentMode != "" && targetKey != currentID {
		archives[currentID] = snapshotBinding(profile)
	}
	delete(archives, targetKey)
	next := cloneMapShallow(profile)
	next = applyBinding(next, snap)
	next["bound_accounts"] = archives
	delete(next, "vault_locked")
	delete(next, "vault_enabled")
	vaultClearToken(userID)
	opWrite(userID, next)
	opDeleteQTStudentExamCache(userID)

	now := opView(userID)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"mode":     asString(now["mode"]),
		"label":    defaultString(modeLabels[asString(now["mode"])], asString(now["mode"])),
		"name":     asString(now["name"]),
		"school":   asString(now["school"]),
		"account":  webProfileAccount(now),
		"accounts": webAccountSummaries(now),
	})
}

// handleWebUnbind 删除账号并清除服务器上保存的加密账号密码。
// 传 id 指定账号；不传 id 或 id 为当前账号时删除当前账号，若还有其它已保存账号则自动切换过去。
func handleWebUnbind(w http.ResponseWriter, r *http.Request) {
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
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "访客模式的账号保存在本机浏览器，请退出访客模式后重新登录"})
		return
	}
	var req struct {
		ID   string `json:"id"`
		Mode string `json:"mode"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req)
	req.ID = strings.TrimSpace(req.ID)
	req.Mode = strings.TrimSpace(req.Mode)

	profile := opView(userID)
	if profile["vault_locked"] == true {
		writeJSON(w, http.StatusLocked, map[string]any{
			"ok": false, "vault_locked": true, "msg": "凭据库已锁定，请输入主密码解锁",
		})
		return
	}
	currentMode := asString(profile["mode"])
	currentID := vaultCurrentAccountID(profile)
	archives := archiveMap(profile)

	// 只删除某个非当前账号存档。
	if req.ID != "" && req.ID != currentID {
		targetKey := ""
		if _, exists := archives[req.ID]; exists {
			targetKey = req.ID
		} else {
			for _, key := range sortedArchiveKeys(archives) {
				snap := asMap(archives[key])
				if key == req.ID || asString(snap["mode"]) == req.ID {
					targetKey = key
					break
				}
			}
		}
		if targetKey == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "未找到要删除的账号"})
			return
		}
		delete(archives, targetKey)
		profile["bound_accounts"] = archives
		delete(profile, "Return")
		delete(profile, "vault_locked")
		delete(profile, "vault_enabled")
		if vaultEnabled(profile) {
			vaults := map[string]any{}
			for id, v := range asMap(profile["vaults"]) {
				if id != targetKey {
					vaults[id] = v
				}
			}
			profile["vaults"] = vaults
			vaultRemoveAccount(userID, targetKey)
		}
		opWrite(userID, profile)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"mode":     currentMode,
			"accounts": webAccountSummaries(opView(userID)),
		})
		return
	}

	kept := map[string]any{}
	for k, v := range profile {
		if strings.HasPrefix(k, "oauth_") || k == "bound_accounts" {
			kept[k] = v
			continue
		}
		drop := false
		for _, f := range bindingFields {
			if k == f {
				drop = true
				break
			}
		}
		if drop {
			continue
		}
		kept[k] = v
	}
	// 删除当前账号后，如果还有其它已保存账号，自动切到其中一个。
	if len(archives) > 0 {
		nextKey := sortedArchiveKeys(archives)[0]
		snap := asMap(archives[nextKey])
		if asString(snap["account_id"]) == "" {
			snap["account_id"] = nextKey
		}
		if asString(snap["account_hint"]) == "" {
			snap["account_hint"] = maskVaultAccount(asString(snap["zh"]))
		}
		delete(archives, nextKey)
		kept = applyBinding(kept, snap)
		kept["bound_accounts"] = archives
	} else {
		kept["bound_accounts"] = map[string]any{}
	}
	if vaultEnabled(profile) {
		vaults := map[string]any{}
		for id, v := range asMap(profile["vaults"]) {
			if id != currentID {
				vaults[id] = v
			}
		}
		if len(vaults) > 0 {
			kept["vaults"] = vaults
		} else {
			delete(kept, "vaults")
		}
		vaultRemoveAccount(userID, currentID)
	}
	// JSON 存储的写入是合并而非覆盖，先删除旧记录再写回保留字段，确保被删账号的凭据彻底清除。
	delete(kept, "Return")
	delete(kept, "vault_locked")
	delete(kept, "vault_enabled")
	opDelete(userID)
	if len(kept) > 0 {
		opWrite(userID, kept)
	}
	opDeleteQTStudentExamCache(userID)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"mode":     asString(kept["mode"]),
		"accounts": webAccountSummaries(opView(userID)),
	})
}

// handleWebProfile 返回当前绑定状态，供设置页展示。
func handleWebProfile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	userID, ok := webRequireLogin(w, r)
	if !ok {
		return
	}
	if isGuestUserKey(userID) {
		name, school, grade, account, errMsg := guestProfile(userID)
		if errMsg != "" {
			writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "msg": errMsg})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"guest":      true,
			"bound":      true,
			"mode":       "qt",
			"mode_label": "七天学堂",
			"account":    account,
			"name":       name,
			"school":     school,
			"grade":      grade,
			"accounts": []map[string]any{{
				"id": "local", "mode": "qt", "label": "七天学堂", "account": account,
				"name": name, "school": school, "current": true,
			}},
		})
		return
	}
	profile := opView(userID)
	mode := asString(profile["mode"])
	label := "未绑定"
	if mode != "" {
		label = defaultString(modeLabels[mode], mode)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"bound":         mode != "",
		"mode":          mode,
		"mode_label":    label,
		"account":       webProfileAccount(profile),
		"name":          asString(profile["name"]),
		"school":        asString(profile["school"]),
		"grade":         asString(profile["grade"]),
		"accounts":      webAccountSummaries(profile),
		"vault_enabled": vaultEnabled(profile),
		"vault_locked":  profile["vault_locked"] == true,
	})
}

// webSubjectByName 在归一化后的科目列表中按名称查找（含总分）。
func webSubjectByName(subjects []any, km string) map[string]any {
	for _, raw := range subjects {
		item := asMap(raw)
		if asString(item["km"]) == km {
			return item
		}
	}
	return nil
}

// webURLList 把上游返回的图片地址数组收敛成 http(s) 字符串列表。
func webURLList(value any) []string {
	out := make([]string, 0)
	for _, raw := range asSlice(value) {
		url := strings.TrimSpace(asString(raw))
		if strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://") {
			out = append(out, url)
		}
	}
	return out
}

// webBuildSubjectDetail 返回单科详情 payload（等第/校内人数/预估排名、答题卡、原卷、作文与选项分布）。
// 这些能力分别来自 SubjectGrade、AnswerCardUrl、Paper、AIEssayReport、SubjectTHDistri。
// 调用方需已完成登录、平台与考试校验；errMsg 非空表示失败。
func webBuildSubjectDetail(userID string, h *CommandHandler, ctx *MessageContext, exams []map[string]any, target map[string]any, km string) (map[string]any, string) {
	guid := asString(target["examGuid"])
	shortIDs := buildQTExamShortIDs(exams)

	detailRes, _, errMsg := h.qtExecuteWithProfile(ctx, "get_question_subjects", func(token string, ui map[string]any) map[string]any {
		subjectsRes := qtGetQuestionSubjectsWithContext(ctx, token, ui, target)
		if subjectsRes["getSuccess"] != true {
			return subjectsRes
		}
		data := asMap(subjectsRes["data"])
		subject := webSubjectByName(asSlice(data["subjects"]), km)
		if subject == nil {
			return map[string]any{"getSuccess": false, "msg": "当前考试没有该科目"}
		}
		out := map[string]any{"subject": subject}
		// 缺考科目只返回状态，不再请求答题卡等附加数据。
		if qtTruthy(subject["absent"]) {
			return map[string]any{"getSuccess": true, "data": out}
		}
		subjectCount := qtSubjectCount(data)
		publishType := asString(asMap(data["exam_info"])["examPublishType"])
		ruleHash := asString(target["ruleHash"])
		hasEssay := len(asMap(subject["ai_essay"])) > 0
		needCards := km != "总分" && asString(subject["responseGuid"]) != ""

		// 以下子请求彼此独立，并行发出以缩短单科详情耗时。
		var (
			wg        sync.WaitGroup
			total     int
			statGrade string
			totalOK   bool
			cardRes   map[string]any
			cardOrig  map[string]any
			paperRes  map[string]any
			essayRes  map[string]any
			distriRes map[string]any
		)
		wg.Add(1)
		go func() {
			defer wg.Done()
			// 校内参考人数与等第（SubjectGrade）；失败时静默降级，不影响答题卡等其它内容。
			total, statGrade, totalOK = qtFetchSubjectTotal(webNewContext(userID, ""), newSevenNetClient(token), ui, target, km, subjectCount)
		}()
		if needCards {
			wg.Add(2)
			go func() {
				defer wg.Done()
				// 答题卡（水印版）。
				cardRes = qtGetQuestionAnswerCardURLWithContext(webNewContext(userID, ""), token, ui, target, subject, true)
			}()
			go func() {
				defer wg.Done()
				// 答题卡原扫描图（isWatermark=false 时平台返回不带 watermark 处理参数的原图链接）。
				cardOrig = qtGetQuestionAnswerCardURLWithContext(webNewContext(userID, ""), token, ui, target, subject, false)
			}()
			wg.Add(1)
			go func() {
				defer wg.Done()
				// 原卷扫描图。
				paperRes = qtGetQuestionPaperWithContext(webNewContext(userID, ""), token, ui, target, subject)
			}()
			if hasEssay {
				wg.Add(1)
				go func() {
					defer wg.Done()
					// 作文作答与统计（仅作文科目调用）。
					essayRes = qtGetQuestionEssayReportWithContext(webNewContext(userID, ""), token, ui, target, subject, publishType)
				}()
			}
			if ruleHash != "" {
				wg.Add(1)
				go func() {
					defer wg.Done()
					// 逐题选项分布。
					distriRes = qtGetQuestionTHDistriWithContext(webNewContext(userID, ""), token, ui, target, subject, ruleHash)
				}()
			}
		}
		wg.Wait()

		if totalOK {
			out["school_total"] = total
			if asString(subject["grade"]) == "" && statGrade != "" {
				out["stat_grade"] = statGrade
			}
		}
		if needCards {
			out["card"] = cardRes
			out["card_orig"] = cardOrig
			out["paper"] = paperRes
			if hasEssay {
				out["essay"] = essayRes
			}
			if ruleHash != "" {
				out["distri"] = distriRes
			}
		}
		return map[string]any{"getSuccess": true, "data": out}
	})
	if errMsg != "" {
		return nil, strings.TrimPrefix(errMsg, "* 错误: ")
	}

	got := asMap(detailRes["data"])
	subject := asMap(got["subject"])
	absent := qtTruthy(subject["absent"])
	grade := qtCleanGrade(defaultString(asString(subject["grade"]), asString(got["stat_grade"])))
	if grade == "" && !absent {
		grade = asString(subject["rating"])
	}
	subjectOut := map[string]any{
		"name":      defaultString(asString(subject["km"]), km),
		"score":     stringOrNA(subject["myScore"]),
		"full":      stringOrNA(subject["fullScore"]),
		"grade":     grade,
		"has_essay": len(asMap(subject["ai_essay"])) > 0,
		"absent":    absent,
	}
	if absent {
		subjectOut["score"] = "缺考"
		subjectOut["has_essay"] = false
	}
	if orig := asString(subject["originalScore"]); orig != "" && orig != asString(subject["myScore"]) {
		subjectOut["original_score"] = orig
		subjectOut["original_full"] = asString(subject["originalFullScore"])
	}
	if p := qtGradePercentText(grade); p != "" {
		subjectOut["grade_percentile"] = p
	}
	if total := asInt(got["school_total"]); total > 0 {
		subjectOut["school_total"] = total
		if start, end, ok := qtEstimateRankRange(grade, total); ok {
			subjectOut["rank_start"] = start
			subjectOut["rank_end"] = end
		}
	}

	payload := map[string]any{
		"ok":         true,
		"exam":       examToWebItem(target, shortIDs[guid]),
		"subject":    subjectOut,
		"cards":      []string{},
		"cards_orig": []string{},
		"papers":     []map[string]any{},
	}

	if cardRes := asMap(got["card"]); len(cardRes) > 0 {
		urls, _ := extractAnswerSheetURLs(cardRes)
		payload["cards"] = webURLList(urls)
	}
	if cardOrigRes := asMap(got["card_orig"]); len(cardOrigRes) > 0 {
		urls, _ := extractAnswerSheetURLs(cardOrigRes)
		orig := webURLList(urls)
		// 原图链接应不带 OSS watermark 处理参数；若平台退化为水印链接则不重复展示。
		filtered := orig[:0]
		for _, u := range orig {
			if !strings.Contains(u, "watermark") {
				filtered = append(filtered, u)
			}
		}
		payload["cards_orig"] = filtered
	}
	if paperRes := asMap(got["paper"]); len(paperRes) > 0 {
		papers := make([]map[string]any, 0)
		for _, rawDoc := range asSlice(paperRes["data"]) {
			doc := asMap(rawDoc)
			urls := webURLList(doc["imgUrls"])
			if len(urls) == 0 {
				continue
			}
			papers = append(papers, map[string]any{
				"subject": defaultString(asString(doc["subject"]), km),
				"urls":    urls,
			})
		}
		payload["papers"] = papers
	}
	if essayRes := asMap(got["essay"]); len(essayRes) > 0 {
		essayData := asMap(essayRes["data"])
		images := webURLList(essayData["myAnswers"])
		if len(images) == 0 {
			images = webURLList(essayData["pdfImgs"])
		}
		if len(essayData) > 0 && (len(images) > 0 || asString(essayData["score"]) != "" || asString(essayData["th"]) != "") {
			essayOut := map[string]any{
				"score":      asString(essayData["score"]),
				"full":       asString(essayData["full"]),
				"avg":        asString(essayData["avg"]),
				"max":        asString(essayData["max"]),
				"high_count": asString(essayData["highCount"]),
				"th":         asString(essayData["th"]),
				"unit":       asString(essayData["unitName"]),
				"images":     images,
			}
			// 仅当 diff 与“最高分 - 个人得分”一致时才视为距最高分（MagicMirror 同口径）。
			if score, err1 := strconv.ParseFloat(strings.TrimSpace(asString(essayData["score"])), 64); err1 == nil {
				if max, err2 := strconv.ParseFloat(strings.TrimSpace(asString(essayData["max"])), 64); err2 == nil {
					if rawDiff := strings.TrimSpace(asString(essayData["diff"])); rawDiff != "" {
						if diff, err3 := strconv.ParseFloat(rawDiff, 64); err3 == nil && diff >= 0 && math.Abs(max-score-diff) < 1e-6 {
							essayOut["diff"] = rawDiff
						}
					}
				}
			}
			payload["essay"] = essayOut
		}
	}
	if distriRes := asMap(got["distri"]); len(distriRes) > 0 {
		rows := make([]map[string]any, 0)
		for _, rawRow := range asSlice(distriRes["data"]) {
			row := asMap(rawRow)
			options := make([]any, 0)
			for _, rawOpt := range asSlice(row["distri"]) {
				opt := asMap(rawOpt)
				options = append(options, map[string]any{
					"key":   asString(opt["key"]),
					"value": asString(opt["value"]),
				})
			}
			if len(options) == 0 {
				continue
			}
			item := map[string]any{"th": asString(row["th"]), "options": options}
			if sortVal := asInt(row["sort"]); sortVal != 0 {
				item["sort"] = sortVal
			}
			rows = append(rows, item)
		}
		rows = webSortDistriRows(rows)
		if len(rows) > 0 {
			payload["distri"] = rows
			optionRows, scoreRows := webBuildDistriGroups(rows)
			payload["distri_options"] = optionRows
			payload["distri_scores"] = scoreRows
		}
	}

	return payload, ""
}

// handleWebExamSubject 返回单科详情：等第/校内人数/预估排名、答题卡、原卷、作文与选项分布。
func handleWebExamSubject(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	userID, ok := webRequireLogin(w, r)
	if !ok {
		return
	}
	guid := strings.TrimSpace(r.URL.Query().Get("guid"))
	km := strings.TrimSpace(r.URL.Query().Get("km"))
	if guid == "" || km == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "缺少考试标识或科目"})
		return
	}
	h, ctx, ok := webAuthHandler(w, userID)
	if !ok {
		return
	}
	if asString(h.userdata["mode"]) != "qt" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "当前绑定平台不支持该查询。"})
		return
	}

	exams, _, errMsg := webLoadClaimedExamsCached(userID, h, ctx)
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

	payload, errMsg := webBuildSubjectDetail(userID, h, ctx, exams, target, km)
	if errMsg != "" {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "msg": errMsg})
		return
	}
	writeJSON(w, http.StatusOK, payload)
}
