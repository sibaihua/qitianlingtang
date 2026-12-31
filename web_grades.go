package main

import (
	"strings"
	"sync"
	"time"
)

type qtExamGradeEntry struct {
	Grade     string
	ExpiresAt time.Time
}

var qtExamGradeCache = struct {
	mu    sync.Mutex
	items map[string]qtExamGradeEntry
}{items: map[string]qtExamGradeEntry{}}

const qtExamGradeTTL = 30 * time.Minute

func qtGradeCacheGet(key string, now time.Time) (string, bool) {
	qtExamGradeCache.mu.Lock()
	defer qtExamGradeCache.mu.Unlock()
	entry, ok := qtExamGradeCache.items[key]
	if !ok {
		return "", false
	}
	if now.After(entry.ExpiresAt) {
		delete(qtExamGradeCache.items, key)
		return "", false
	}
	return entry.Grade, true
}

func qtGradeCachePut(key, grade string, now time.Time) {
	qtExamGradeCache.mu.Lock()
	defer qtExamGradeCache.mu.Unlock()
	if len(qtExamGradeCache.items) > 2000 {
		for k, v := range qtExamGradeCache.items {
			if now.After(v.ExpiresAt) {
				delete(qtExamGradeCache.items, k)
			}
		}
	}
	qtExamGradeCache.items[key] = qtExamGradeEntry{Grade: grade, ExpiresAt: now.Add(qtExamGradeTTL)}
}

// webAttachExamGrades 通过 ScoreReport(总分) 为每场考试补上总分等第，供首页等第趋势图使用。
// 并发 4 路请求并缓存 30 分钟；失败时静默留空，不影响考试列表其它字段。
func webAttachExamGrades(ctx *MessageContext, h *CommandHandler, userID string, items []webExamItem) {
	if len(items) == 0 {
		return
	}
	account := strings.ToLower(strings.TrimSpace(asString(h.userdata["zh"])))
	_, _, _ = h.qtExecuteWithProfile(ctx, "web_exam_grades", func(token string, userInfo map[string]any) map[string]any {
		schoolGuid := asString(userInfo["schoolGuid"])
		gradeLevel := qtRequestGrade(userInfo)
		if schoolGuid == "" || gradeLevel == "" {
			return map[string]any{"getSuccess": false, "msg": "缺少学校或年级信息"}
		}
		now := time.Now()
		prefix := userID + "|" + account + "|"

		type gradeJob struct {
			idx  int
			guid string
			key  string
		}
		jobs := make([]gradeJob, 0)
		for i := range items {
			if items[i].GUID == "" {
				continue
			}
			key := prefix + items[i].GUID + "|" + items[i].Score
			if g, ok := qtGradeCacheGet(key, now); ok {
				items[i].Grade = g
				continue
			}
			jobs = append(jobs, gradeJob{idx: i, guid: items[i].GUID, key: key})
		}
		if len(jobs) == 0 {
			return map[string]any{"getSuccess": true}
		}

		workers := 6
		if len(jobs) < workers {
			workers = len(jobs)
		}
		ch := make(chan gradeJob)
		var mu sync.Mutex
		var wg sync.WaitGroup
		var authFail map[string]any
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				localCtx := webNewContext(userID, "")
				client := newSevenNetClient(token)
				for job := range ch {
					res := client.postService(localCtx, "publicszoneui.service/QuestionNService/ScoreReport", map[string]string{
						"examGuid":   job.guid,
						"schoolGuid": schoolGuid,
						"grade":      gradeLevel,
						"km":         "总分",
					})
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
					// 同一份 ScoreReport(总分) 的 km_list 已包含各科等第，顺手写入成长轨迹缓存。
					if subs := qtExamSubjectGradesFromReport(res); len(subs) > 0 {
						qtExamSubjectCachePut(job.key, subs, time.Now())
					}
					info := asMap(asMap(res["data"])["km_info"])
					grade := strings.ToUpper(strings.TrimSpace(asString(info["grade"])))
					if grade == "" || grade == "-" || grade == "—" {
						continue
					}
					qtGradeCachePut(job.key, grade, time.Now())
					mu.Lock()
					items[job.idx].Grade = grade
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
}
