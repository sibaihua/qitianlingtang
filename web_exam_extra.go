package main

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	qtOptionKeyPattern    = regexp.MustCompile(`^[A-H]+$`)
	qtPercentNumberRegexp = regexp.MustCompile(`^\d+(?:\.\d+)?`)
)

func qtGradeKey(grade string) string {
	code := strings.ToUpper(strings.TrimSpace(grade))
	if code == "E1" {
		code = "E"
	}
	return code
}

func qtFormatPercentNumber(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// qtGradePercentText 把等第换算成校内比例区间文案（如 B4 → 36-43%，A1 → 前1%）。
func qtGradePercentText(grade string) string {
	ratio, ok := qtGradeRankPercent[qtGradeKey(grade)]
	if !ok {
		return ""
	}
	if ratio[0] == 0 {
		return "前" + qtFormatPercentNumber(ratio[1]) + "%"
	}
	return qtFormatPercentNumber(ratio[0]) + "-" + qtFormatPercentNumber(ratio[1]) + "%"
}

// qtCleanGrade 返回可用于展示/换算的等第，无效占位符返回空串。
func qtCleanGrade(grade string) string {
	g := strings.TrimSpace(grade)
	if g == "-" || g == "—" {
		return ""
	}
	return g
}

// qtWebSubjects 返回除“总分”外的全部科目（含缺考与仅有分数、无答题卡的科目）。
func qtWebSubjects(subjectsData map[string]any) []map[string]any {
	all := qtMapSlice(asSlice(subjectsData["subjects"]))
	out := make([]map[string]any, 0, len(all))
	for _, subject := range all {
		km := asString(subject["km"])
		if km == "" || km == "总分" {
			continue
		}
		out = append(out, subject)
	}
	return out
}

func qtFirstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// webBuildDistriGroups 把 SubjectTHDistri 的逐题数据按 MagicMirror 口径分成：
// 选项分布（选项键为 A-H 组合，保留“漏填”等非字母桶）与得分区间分布（0% 区间隐藏，整题全 0 则省略）。
func webBuildDistriGroups(rows []map[string]any) ([]map[string]any, []map[string]any) {
	optionsRows := make([]map[string]any, 0)
	scoreRows := make([]map[string]any, 0)
	for _, row := range rows {
		th := asString(row["th"])
		rawOpts := asSlice(row["options"])
		bins := make([]map[string]any, 0, len(rawOpts))
		hasOptionKey := false
		for _, rawOpt := range rawOpts {
			opt := asMap(rawOpt)
			key := strings.TrimSpace(asString(opt["key"]))
			if key == "" || key == "-" || key == "—" {
				continue
			}
			if qtOptionKeyPattern.MatchString(key) {
				hasOptionKey = true
			}
			rawVal := strings.TrimSpace(asString(opt["value"]))
			if rawVal == "" {
				continue
			}
			percent := -1.0
			if m := qtPercentNumberRegexp.FindString(rawVal); m != "" {
				if n, err := strconv.ParseFloat(m, 64); err == nil && n >= 0 && n <= 100 {
					percent = n
				}
			}
			display := rawVal
			if percent >= 0 {
				display = qtFormatPercentNumber(percent) + "%"
			}
			bins = append(bins, map[string]any{"key": key, "value": display, "percent": percent})
		}
		if len(bins) == 0 {
			continue
		}
		if hasOptionKey {
			optionsRows = append(optionsRows, map[string]any{"th": th, "bins": bins})
			continue
		}
		nonzero := make([]map[string]any, 0, len(bins))
		for _, b := range bins {
			if p, ok := b["percent"].(float64); ok && p == 0 {
				continue
			}
			nonzero = append(nonzero, b)
		}
		if len(nonzero) > 0 {
			scoreRows = append(scoreRows, map[string]any{"th": th, "bins": nonzero})
		}
	}
	return optionsRows, scoreRows
}

// webSortDistriRows 依据分题列表里的 sort 字段稳定排序（缺失时保持平台原顺序）。
func webSortDistriRows(rows []map[string]any) []map[string]any {
	if len(rows) < 2 {
		return rows
	}
	type keyed struct {
		row  map[string]any
		sort int
		idx  int
	}
	items := make([]keyed, 0, len(rows))
	hasSort := false
	for i, row := range rows {
		s := asInt(row["sort"])
		if s != 0 {
			hasSort = true
		}
		items = append(items, keyed{row: row, sort: s, idx: i})
	}
	if !hasSort {
		return rows
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].sort != items[j].sort {
			return items[i].sort < items[j].sort
		}
		return items[i].idx < items[j].idx
	})
	out := make([]map[string]any, len(items))
	for i, it := range items {
		out[i] = it.row
	}
	return out
}
