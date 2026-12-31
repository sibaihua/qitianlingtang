package main

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// qtExamSubjectGrade 是某场考试里单科的等第记录（仅保留有等第的非缺考科目）。
type qtExamSubjectGrade struct {
	Name  string `json:"name"`
	Score string `json:"score"`
	Grade string `json:"grade"`
}

type qtExamSubjectCacheEntry struct {
	Subjects  []qtExamSubjectGrade
	ExpiresAt time.Time
}

var qtExamSubjectCache = struct {
	mu    sync.Mutex
	items map[string]qtExamSubjectCacheEntry
}{items: map[string]qtExamSubjectCacheEntry{}}

const qtExamSubjectCacheTTL = 30 * time.Minute

func qtExamSubjectCacheGet(key string, now time.Time) ([]qtExamSubjectGrade, bool) {
	qtExamSubjectCache.mu.Lock()
	defer qtExamSubjectCache.mu.Unlock()
	entry, ok := qtExamSubjectCache.items[key]
	if !ok {
		return nil, false
	}
	if now.After(entry.ExpiresAt) {
		delete(qtExamSubjectCache.items, key)
		return nil, false
	}
	return entry.Subjects, true
}

func qtExamSubjectCachePut(key string, subjects []qtExamSubjectGrade, now time.Time) {
	if len(subjects) == 0 {
		return
	}
	qtExamSubjectCache.mu.Lock()
	defer qtExamSubjectCache.mu.Unlock()
	if len(qtExamSubjectCache.items) > 4000 {
		for k, v := range qtExamSubjectCache.items {
			if now.After(v.ExpiresAt) {
				delete(qtExamSubjectCache.items, k)
			}
		}
	}
	qtExamSubjectCache.items[key] = qtExamSubjectCacheEntry{Subjects: subjects, ExpiresAt: now.Add(qtExamSubjectCacheTTL)}
}

// qtGrowthGrade 只保留可用于等第轨迹的 A-E 等第，过滤 “- / -- / N/A” 等占位符。
func qtGrowthGrade(grade string) string {
	g := strings.TrimSpace(qtCleanGrade(grade))
	if g == "" || strings.Trim(g, "-—–_ ") == "" {
		return ""
	}
	r := []rune(strings.ToUpper(g))[0]
	if r < 'A' || r > 'E' {
		return ""
	}
	return g
}

// qtExamSubjectGradesFromReport 从 ScoreReport(总分) 的 km_list 中提取各科等第。
// 口径与考试详情页一致：缺考 / 无等第的科目跳过，赋分科目取 fuScore，grade 缺失时回退 rating。
func qtExamSubjectGradesFromReport(res map[string]any) []qtExamSubjectGrade {
	if res == nil || res["getSuccess"] != true {
		return nil
	}
	rows := asSlice(asMap(res["data"])["km_list"])
	out := make([]qtExamSubjectGrade, 0, len(rows))
	for _, raw := range rows {
		row := asMap(raw)
		km := strings.TrimSpace(asString(row["km"]))
		if km == "" || km == "总分" {
			continue
		}
		score := strings.TrimSpace(asString(row["score"]))
		if asInt(row["kmTag"]) == -100 || strings.EqualFold(score, "缺考") {
			continue
		}
		grade := qtGrowthGrade(asString(row["grade"]))
		if grade == "" {
			grade = qtGrowthGrade(asString(row["rating"]))
		}
		if grade == "" {
			continue
		}
		if asInt(row["isFu"]) == 1 || qtTruthy(row["fuTag"]) {
			fu := strings.TrimSpace(asString(row["fuScore"]))
			if fu != "" && fu != "-" {
				if _, err := strconv.ParseFloat(fu, 64); err == nil {
					score = fu
				}
			}
		}
		out = append(out, qtExamSubjectGrade{Name: km, Score: score, Grade: grade})
	}
	return out
}

type webSubjectGradeJob struct {
	guid string
	key  string
	exam map[string]any
}

// webLoadExamSubjectGrades 为每场考试补齐各科等第，优先命中 30 分钟内存缓存
// （列表接口补总分等第时也会顺带写入同一份缓存）。未命中时并发请求 ScoreReport(总分)。
func webLoadExamSubjectGrades(userID string, h *CommandHandler, ctx *MessageContext, exams []map[string]any) (map[string][]qtExamSubjectGrade, string) {
	out := make(map[string][]qtExamSubjectGrade, len(exams))
	account := strings.ToLower(strings.TrimSpace(asString(h.userdata["zh"])))
	prefix := userID + "|" + account + "|"
	now := time.Now()
	jobs := make([]webSubjectGradeJob, 0)
	for _, exam := range exams {
		guid := asString(exam["examGuid"])
		if guid == "" {
			continue
		}
		key := prefix + guid + "|" + asString(exam["score"])
		if subs, ok := qtExamSubjectCacheGet(key, now); ok {
			out[guid] = subs
			continue
		}
		jobs = append(jobs, webSubjectGradeJob{guid: guid, key: key, exam: exam})
	}
	if len(jobs) == 0 {
		return out, ""
	}

	_, _, errMsg := h.qtExecuteWithProfile(ctx, "web_growth", func(token string, userInfo map[string]any) map[string]any {
		workers := 6
		if len(jobs) < workers {
			workers = len(jobs)
		}
		ch := make(chan webSubjectGradeJob)
		var mu sync.Mutex
		var wg sync.WaitGroup
		var authFail map[string]any
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for job := range ch {
					localCtx := webNewContext(userID, "")
					res := qtFetchScoreReport(localCtx, newSevenNetClient(token), qtSubjectBaseParams(userInfo, job.exam), "总分")
					if res["getSuccess"] != true {
						if qtShouldRelogin(res) {
							mu.Lock()
							if authFail == nil {
								authFail = res
							}
							mu.Unlock()
						}
						continue
					}
					subs := qtExamSubjectGradesFromReport(res)
					qtExamSubjectCachePut(job.key, subs, time.Now())
					mu.Lock()
					out[job.guid] = subs
					mu.Unlock()
				}
			}()
		}
		for _, job := range jobs {
			ch <- job
		}
		close(ch)
		wg.Wait()
		if authFail != nil {
			return authFail
		}
		return map[string]any{"getSuccess": true}
	})
	return out, errMsg
}

type webGrowthPoint struct {
	GUID  string `json:"guid"`
	Name  string `json:"name"`
	Time  string `json:"time"`
	Type  string `json:"type"`
	Score string `json:"score"`
	Grade string `json:"grade"`
	// Major 表示该场考试是多科大考（该场有等第的科目数 >= 2），用于前端大圆点呈现。
	Major bool `json:"major"`
}

type webGrowthSubject struct {
	Name   string           `json:"name"`
	Count  int              `json:"count"`
	Points []webGrowthPoint `json:"points"`
}

// webGrowthSubjectOrder 固定常见科目的展示顺序，未列出的科目按首次出现顺序追加。
var webGrowthSubjectOrder = []string{"语文", "数学", "英语", "物理", "化学", "生物", "政治", "历史", "地理"}

// webBuildGrowthSubjects 把按时间升序排列的考试与各科等第汇总成“每科一条轨迹”。
func webBuildGrowthSubjects(orderedExams []map[string]any, grades map[string][]qtExamSubjectGrade) []webGrowthSubject {
	byName := map[string]*webGrowthSubject{}
	order := make([]string, 0)
	for _, exam := range orderedExams {
		guid := asString(exam["examGuid"])
		examGrades := grades[guid]
		major := len(examGrades) >= 2
		for _, sg := range examGrades {
			sub := byName[sg.Name]
			if sub == nil {
				sub = &webGrowthSubject{Name: sg.Name}
				byName[sg.Name] = sub
				order = append(order, sg.Name)
			}
			sub.Points = append(sub.Points, webGrowthPoint{
				GUID:  guid,
				Name:  defaultString(asString(exam["examName"]), "未命名考试"),
				Time:  asString(exam["time"]),
				Type:  defaultString(asString(exam["type"]), "考试"),
				Score: sg.Score,
				Grade: sg.Grade,
				Major: major,
			})
			sub.Count = len(sub.Points)
		}
	}
	out := make([]webGrowthSubject, 0, len(order))
	seen := map[string]bool{}
	for _, name := range webGrowthSubjectOrder {
		if sub, ok := byName[name]; ok {
			out = append(out, *sub)
			seen[name] = true
		}
	}
	for _, name := range order {
		if seen[name] {
			continue
		}
		out = append(out, *byName[name])
	}
	return out
}

// handleWebGrowth 返回单科成长轨迹：按科目汇总历次考试的等第变化（时间升序）。
func handleWebGrowth(w http.ResponseWriter, r *http.Request) {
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
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "msg": "当前仅支持七天学堂账号，请在设置中重新绑定。"})
		return
	}
	exams, userInfo, errMsg := webLoadClaimedExamsCached(userID, h, ctx)
	if errMsg != "" {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "msg": strings.TrimPrefix(errMsg, "* 错误: ")})
		return
	}
	ordered := make([]map[string]any, 0, len(exams))
	for _, exam := range exams {
		if asString(exam["examGuid"]) != "" {
			ordered = append(ordered, exam)
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		ti, tj := asString(ordered[i]["time"]), asString(ordered[j]["time"])
		if ti == tj {
			return asString(ordered[i]["examName"]) < asString(ordered[j]["examName"])
		}
		return ti < tj
	})
	grades, errMsg := webLoadExamSubjectGrades(userID, h, ctx, ordered)
	if errMsg != "" && len(grades) == 0 && len(ordered) > 0 {
		writeJSON(w, http.StatusBadGateway, map[string]any{"ok": false, "msg": strings.TrimPrefix(errMsg, "* 错误: ")})
		return
	}
	subjects := webBuildGrowthSubjects(ordered, grades)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"student":       qtProfileStudentName(userInfo),
		"school":        defaultString(asString(userInfo["schoolName"]), asString(h.userdata["school"])),
		"exam_total":    len(ordered),
		"subject_total": len(subjects),
		"updated_at":    time.Now().Format("2006-01-02 15:04"),
		"subjects":      subjects,
	})
}
