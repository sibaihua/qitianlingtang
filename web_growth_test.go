package main

import (
	"testing"
	"time"
)

func TestQTExamSubjectGradesFromReport(t *testing.T) {
	res := map[string]any{
		"getSuccess": true,
		"data": map[string]any{
			"km_list": []any{
				map[string]any{"km": "总分", "score": "506.5", "grade": "B4"},
				map[string]any{"km": "语文", "score": "110", "grade": "B1"},
				map[string]any{"km": "数学", "score": "缺考", "kmTag": -100, "grade": "A1"},
				map[string]any{"km": "英语", "score": "124.5", "grade": "-", "rating": "A3"},
				map[string]any{"km": "化学", "score": "65", "grade": "C3", "isFu": 1, "fuScore": "72"},
				map[string]any{"km": "物理", "score": "58", "grade": "", "rating": "--"},
			},
		},
	}
	got := qtExamSubjectGradesFromReport(res)
	want := []qtExamSubjectGrade{
		{Name: "语文", Score: "110", Grade: "B1"},
		{Name: "英语", Score: "124.5", Grade: "A3"},
		{Name: "化学", Score: "72", Grade: "C3"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d subjects %#v, want %#v", len(got), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("subject[%d] = %#v, want %#v", i, got[i], want[i])
		}
	}

	if got := qtExamSubjectGradesFromReport(map[string]any{"getSuccess": false}); len(got) != 0 {
		t.Fatalf("failed report should return no grades, got %#v", got)
	}
}

func TestWebBuildGrowthSubjectsOrderAndPoints(t *testing.T) {
	ordered := []map[string]any{
		{"examGuid": "e1", "examName": "第一次月考", "time": "2026-10-29", "type": "月考"},
		{"examGuid": "e2", "examName": "数学周测", "time": "2026-11-05", "type": "周测"},
		{"examGuid": "e3", "examName": "期中", "time": "2026-11-19", "type": "期末"},
	}
	grades := map[string][]qtExamSubjectGrade{
		"e1": {
			{Name: "数学", Score: "92", Grade: "B2"},
			{Name: "语文", Score: "112", Grade: "A4"},
			{Name: "化学", Score: "70", Grade: "B3"},
		},
		"e2": {
			{Name: "数学", Score: "105", Grade: "A5"},
		},
		"e3": {
			{Name: "英语", Score: "131", Grade: "A2"},
			{Name: "数学", Score: "118", Grade: "A3"},
		},
	}
	subjects := webBuildGrowthSubjects(ordered, grades)
	names := make([]string, 0, len(subjects))
	for _, s := range subjects {
		names = append(names, s.Name)
	}
	wantOrder := []string{"语文", "数学", "英语", "化学"}
	if len(names) != len(wantOrder) {
		t.Fatalf("subjects = %v, want %v", names, wantOrder)
	}
	for i := range wantOrder {
		if names[i] != wantOrder[i] {
			t.Fatalf("subject order = %v, want %v", names, wantOrder)
		}
	}

	math := subjects[1]
	if math.Count != 3 || len(math.Points) != 3 {
		t.Fatalf("math count = %d points = %d, want 3", math.Count, len(math.Points))
	}
	wantTimes := []string{"2026-10-29", "2026-11-05", "2026-11-19"}
	wantGrades := []string{"B2", "A5", "A3"}
	for i, p := range math.Points {
		if p.Time != wantTimes[i] || p.Grade != wantGrades[i] || p.GUID != ordered[i]["examGuid"] {
			t.Fatalf("math point[%d] = %#v", i, p)
		}
	}
	if math.Points[2].Name != "期中" || math.Points[2].Type != "期末" || math.Points[2].Score != "118" {
		t.Fatalf("math point meta = %#v", math.Points[2])
	}
	// 多科大考（该场有等第科目数 >= 2）标记 major，用于大圆点呈现；单科周测不标记。
	if !math.Points[0].Major || math.Points[1].Major || !math.Points[2].Major {
		t.Fatalf("major flags = %v/%v/%v, want true/false/true", math.Points[0].Major, math.Points[1].Major, math.Points[2].Major)
	}
}

func TestQTExamSubjectCacheTTL(t *testing.T) {
	key := "test-user|account|exam-guid|score"
	now := time.Now()
	qtExamSubjectCachePut(key, []qtExamSubjectGrade{{Name: "语文", Score: "110", Grade: "B1"}}, now)
	got, ok := qtExamSubjectCacheGet(key, now.Add(time.Minute))
	if !ok || len(got) != 1 || got[0].Grade != "B1" {
		t.Fatalf("cache hit failed: ok=%v got=%#v", ok, got)
	}
	if _, ok := qtExamSubjectCacheGet(key, now.Add(qtExamSubjectCacheTTL+time.Second)); ok {
		t.Fatal("expired cache entry should miss")
	}
	qtExamSubjectCachePut("empty-key", nil, now)
	if _, ok := qtExamSubjectCacheGet("empty-key", now); ok {
		t.Fatal("empty subject list should not be cached")
	}
}
