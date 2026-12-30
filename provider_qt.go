package main

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	qtPasswordSuffix      = "{MTgyMjU2MDU0MjF7c3pvbmV9}"
	qtHashDigitsLen       = 50
	qtStudentExamCacheTTL = 5 * time.Minute
	qtAESKey              = "c0f1a30cba2147949ee71cf71cba3c20"
)

var qtSevenNetCipherBlock = mustAESCipherBlock(qtAESKey)

var schoolMapping = map[string]string{
	"北京师范大学宁德实验学校": "北师大宁德实验学校",
	"08福安市第八中学":    "福安八中",
	"福安市第八中学":      "福安八中",
	"31福安市德艺学校":    "福安德艺中学",
	"31福安市德艺中学":    "福安德艺中学",
	"福安市德艺学校":      "福安德艺中学",
	"福安市第二中学":      "福安二中",
	"福安市高级中学":      "福安高级中学",
	"19福安市老区中学":    "福安老区中学",
	"06福安市第六中学":    "福安六中",
	"福安市第六中学":      "福安六中",
	"03福安市第三中学":    "福安三中",
	"福安市第三中学":      "福安三中",
	"福安市第一中学":      "福安一中",
	"福建省福安第一中学":    "福安一中",
	"福建省福安一中":      "福安一中",
	"35福安市扆山中学":    "福安扆山中学",
	"福安市扆山中学":      "福安扆山中学",
	"福鼎市第二中学":      "福鼎二中",
	"福鼎六中山前校区":     "福鼎六中",
	"福鼎市第六中学":      "福鼎六中",
	"福鼎茂华高级中学":     "福鼎茂华学校",
	"福鼎市茂华学校":      "福鼎茂华学校",
	"福鼎市第七中学（福鼎市店下职业高级中学）": "福鼎七中",
	"福鼎市第七中学高中部":           "福鼎七中",
	"福鼎市第三中学":              "福鼎三中",
	"福鼎市第三中学（沙埕校区）":        "福鼎三中",
	"福鼎市第三中学2024":          "福鼎三中",
	"福鼎市第四中学":              "福鼎四中",
	"福鼎市第五中学":              "福鼎五中",
	"福鼎市第一中学":              "福鼎一中",
	"福建省福鼎第一中学":            "福鼎一中",
	"福建省福鼎市第一中学":           "福鼎一中",
	"古田县第六中学":              "古田六中",
	"古田县第三中学":              "古田三中",
	"古田县溪山高级中学":            "古田溪山高级中学",
	"宁德市古田溪山高级中学":          "古田溪山高级中学",
	"宁德市古田溪山高级中学有限公司":      "古田溪山高级中学",
	"古田县第一中学":              "古田一中",
	"古田县玉田中学":              "古田玉田中学",
	"古田县职业中专学校":            "古田职业中专学校",
	"宁德市博雅培文学校":            "宁德博雅培文学校",
	"宁德市博雅外国语高级中学有限公司":     "宁德博雅外国语高级中学",
	"福建省宁德市鼎石高级中学":         "宁德鼎石高级中学",
	"福建省宁德市鼎石高级中学有限公司":     "宁德鼎石高级中学",
	"宁德市鼎石高级中学":            "宁德鼎石高级中学",
	"宁德市第二中学":              "宁德二中",
	"宁德市高级中学":              "宁德高级中学",
	"宁德实验学校":               "宁德国杰高级中学",
	"宁德市国杰高级中学":            "宁德国杰高级中学",
	"宁德市国杰高级中学有限公司":        "宁德国杰高级中学",
	"宁德市衡水育才中学":            "宁德衡水育才中学",
	"宁德市第九中学":              "宁德九中",
	"宁德市第六中学":              "宁德六中",
	"00宁德市民族中学":            "宁德民中",
	"宁德市民族中学":              "宁德民中",
	"宁德市第四中学":              "宁德四中",
	"宁德市第五中学":              "宁德五中",
	"福建省宁德第一中学":            "宁德一中",
	"福建省宁德市第一中学":           "宁德一中",
	"宁德第一中学":               "宁德一中",
	"宁德市第一中学":              "宁德一中",
	"福建省屏南第二中学":            "屏南二中",
	"屏南县第二中学":              "屏南二中",
	"屏南县第三中学":              "屏南三中",
	"福建省屏南职业中专学校":          "屏南县职业中专学校",
	"屏南职业中专学校":             "屏南县职业中专学校",
	"屏南县第一中学":              "屏南一中",
	"寿宁县第二中学":              "寿宁二中",
	"寿宁县第四中学":              "寿宁四中",
	"寿宁县第一中学":              "寿宁一中",
	"福建宏翔高级中学":             "霞浦宏翔高级中学",
	"福建宏翔高级中学有限公司":         "霞浦宏翔高级中学",
	"宁德市宏翔高级中学":            "霞浦宏翔高级中学",
	"宁德市宏翔投资有限公司":          "霞浦宏翔高级中学",
	"霞浦县宏翔高级中学":            "霞浦宏翔高级中学",
	"霞浦县第六中学":              "霞浦六中",
	"霞浦县民族中学":              "霞浦民中",
	"霞浦县第七中学":              "霞浦七中",
	"霞浦县第三中学":              "霞浦三中",
	"福建省霞浦职业中专学校":          "霞浦县职业中专学校",
	"福建省霞浦第一中学":            "霞浦一中",
	"霞浦县第一中学":              "霞浦一中",
	"福建省柘荣职业技术学校":          "柘荣县职业技术学校",
	"柘荣县第一中学":              "柘荣一中",
	"周宁县第二中学":              "周宁二中",
	"周宁县第十中学":              "周宁十中",
	"周宁县第一中学":              "周宁一中",
}

var qtBindableSchools = map[string]struct{}{
	"北师大宁德实验学校":   {},
	"福安八中":        {},
	"福安德艺中学":      {},
	"福安二中":        {},
	"福安高级中学":      {},
	"福安老区中学":      {},
	"福安六中":        {},
	"福安三中":        {},
	"福安一中":        {},
	"福安扆山中学":      {},
	"福鼎二中":        {},
	"福鼎六中":        {},
	"福鼎茂华学校":      {},
	"福鼎七中":        {},
	"福鼎三中":        {},
	"福鼎四中":        {},
	"福鼎五中":        {},
	"福鼎一中":        {},
	"古田六中":        {},
	"古田三中":        {},
	"古田溪山高级中学":    {},
	"古田一中":        {},
	"古田玉田中学":      {},
	"古田职业中专学校":    {},
	"宁德博雅培文学校":    {},
	"宁德博雅外国语高级中学": {},
	"宁德鼎石高级中学":    {},
	"宁德二中":        {},
	"宁德高级中学":      {},
	"宁德国杰高级中学":    {},
	"宁德衡水育才中学":    {},
	"宁德九中":        {},
	"宁德六中":        {},
	"宁德民中":        {},
	"宁德四中":        {},
	"宁德五中":        {},
	"宁德一中":        {},
	"屏南二中":        {},
	"屏南三中":        {},
	"屏南县职业中专学校":   {},
	"屏南一中":        {},
	"寿宁二中":        {},
	"寿宁四中":        {},
	"寿宁一中":        {},
	"霞浦宏翔高级中学":    {},
	"霞浦六中":        {},
	"霞浦民中":        {},
	"霞浦七中":        {},
	"霞浦三中":        {},
	"霞浦县职业中专学校":   {},
	"霞浦一中":        {},
	"柘荣县职业技术学校":   {},
	"柘荣一中":        {},
	"周宁二中":        {},
	"周宁十中":        {},
	"周宁一中":        {},
}

const (
	qtPublicBaseURL  = "https://szone-public.7net.cc/"
	qtMiniAppVersion = "4.6.4"
)

type SevenNetClient struct {
	baseURL string
	token   string
	version string
	client  *http.Client
}

func newSevenNetClient(token string) *SevenNetClient {
	return &SevenNetClient{
		baseURL: qtPublicBaseURL,
		token:   token,
		version: qtMiniAppVersion,
		client:  httpClient(20 * time.Second),
	}
}

func pkcs7Unpad(data []byte) []byte {
	if len(data) == 0 {
		return nil
	}
	padding := int(data[len(data)-1])
	if padding <= 0 || padding > len(data) {
		return data
	}
	return data[:len(data)-padding]
}

func decryptECBJSON(key, encrypted string) (any, error) {
	if encrypted == "" {
		return map[string]any{}, nil
	}
	block := qtSevenNetCipherBlock
	if key != qtAESKey {
		var err error
		block, err = newAESCipherBlock(key)
		if err != nil {
			return nil, err
		}
	}
	rawEncrypted, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		return nil, err
	}
	if len(rawEncrypted)%block.BlockSize() != 0 {
		return nil, fmt.Errorf("invalid encrypted payload size")
	}

	decrypted := make([]byte, len(rawEncrypted))
	for start := 0; start < len(rawEncrypted); start += block.BlockSize() {
		block.Decrypt(decrypted[start:start+block.BlockSize()], rawEncrypted[start:start+block.BlockSize()])
	}
	decrypted = pkcs7Unpad(decrypted)

	var result any
	if err := json.Unmarshal(decrypted, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func qtEncodePassword(password string) string {
	return base64.StdEncoding.EncodeToString([]byte(password + qtPasswordSuffix))
}

func qtNormalizeGrade(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "g1", "a10", "高一", "高1":
		return "高一", true
	case "g2", "a11", "高二", "高2":
		return "高二", true
	case "g3", "a12", "高三", "高3":
		return "高三", true
	default:
		return "", false
	}
}

func qtMapSchoolName(school string) string {
	return normalizeSchoolName(school)
}

// qtMiniAppUserAgent 模拟七天小程序 / WebView 的请求头形态。
func qtMiniAppUserAgent() string {
	return "Mozilla/5.0 (Linux; Android 12; ALA-AN70 Build/V417IR; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/110.0.5481.154 Mobile Safari/537.36"
}

// qtMiniAppOpenID 生成小程序登录使用的稳定 openId（与 MagicMirror 的命名空间保持一致）。
func qtMiniAppOpenID(account string) string {
	sum := sha256.Sum256([]byte("magicmirror:septnet:miniapp:openid:v1:" + strings.TrimSpace(account)))
	return hex.EncodeToString(sum[:])[:28]
}

func qtTruthy(value any) bool {
	switch v := value.(type) {
	case bool:
		return v
	case string:
		return v == "true" || v == "1" || strings.EqualFold(v, "yes")
	default:
		return asInt(value) != 0
	}
}

// requestWithContext 调用七天小程序接口面（szone-public）：
// 明文表单，token 与 version 作为表单参数，响应仍可能使用平台静态密钥 ECB 加密。
func (c *SevenNetClient) requestWithContext(ctx *MessageContext, method, route string, form url.Values) map[string]any {
	if form == nil {
		form = url.Values{}
	}
	form.Set("version", c.version)
	form.Set("token", c.token)

	requestURL := strings.TrimRight(c.baseURL, "/") + "/" + strings.TrimLeft(route, "/")
	var body io.Reader
	if method == http.MethodGet {
		requestURL += "?" + form.Encode()
	} else {
		body = strings.NewReader(form.Encode())
	}

	req, err := http.NewRequestWithContext(messageContext(ctx), method, requestURL, body)
	if err != nil {
		return map[string]any{"getSuccess": false, "code": -1, "msg": err.Error()}
	}
	copyHeaders(req, map[string]string{
		"Accept-Charset":  "UTF-8",
		"Accept-Encoding": "gzip",
		"Connection":      "Keep-Alive",
		"User-Agent":      qtMiniAppUserAgent(),
		"Version":         c.version,
	})
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8;")
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return map[string]any{"getSuccess": false, "code": -1, "msg": err.Error()}
	}
	defer resp.Body.Close()

	raw, err := readResponseBody(resp)
	if err != nil {
		return map[string]any{"getSuccess": false, "code": -1, "msg": err.Error()}
	}

	var resJSON map[string]any
	if err := json.Unmarshal(raw, &resJSON); err != nil {
		return map[string]any{"getSuccess": false, "code": -1, "msg": err.Error()}
	}

	status := asInt(resJSON["status"])
	message := asString(resJSON["message"])
	if status != 200 {
		return map[string]any{
			"getSuccess": false,
			"code":       status,
			"msg":        message,
			"data":       resJSON["data"],
		}
	}

	dataAny := resJSON["data"]
	responseBodyForLog := any(resJSON)
	if dataMap := asMap(dataAny); qtTruthy(dataMap["isEncrypt"]) {
		decrypted, err := decryptECBJSON(qtAESKey, asString(dataMap["content"]))
		if err != nil {
			return map[string]any{"getSuccess": false, "code": -1, "msg": "解密七天网络返回结果失败"}
		}
		dataAny = decrypted
		responseBodyForLog = map[string]any{
			"status":            resJSON["status"],
			"message":           resJSON["message"],
			"data":              decrypted,
			"encrypted_payload": asString(dataMap["content"]),
		}
	}
	requestBodyForLog := ""
	if method == http.MethodPost {
		requestBodyForLog = form.Encode()
	}
	logAdminThirdPartyRequest(ctx, "7net", method, requestURL, requestBodyForLog, responseBodyForLog, nil)

	return map[string]any{
		"getSuccess": true,
		"code":       status,
		"msg":        message,
		"data":       dataAny,
	}
}

func (c *SevenNetClient) postService(ctx *MessageContext, route string, params map[string]string) map[string]any {
	form := url.Values{}
	for key, value := range params {
		form.Set(key, value)
	}
	return c.requestWithContext(ctx, http.MethodPost, route, form)
}

func (c *SevenNetClient) loginWithContext(ctx *MessageContext, userCode, password string) map[string]any {
	c.token = ""
	form := url.Values{}
	form.Set("userCode", strings.TrimSpace(userCode))
	form.Set("userPass", password)
	form.Set("openId", qtMiniAppOpenID(userCode))
	form.Set("unionid", "")
	res := c.requestWithContext(ctx, http.MethodPost, "publicszoneui.service/XCXService/Login", form)
	if res["getSuccess"] == true {
		token := asString(asMap(res["data"])["token"])
		if token == "" {
			return map[string]any{"getSuccess": false, "code": -1, "msg": "登录成功但未返回令牌"}
		}
		c.token = token
	}
	return res
}

func (c *SevenNetClient) getUserInfoWithContext(ctx *MessageContext) map[string]any {
	return c.postService(ctx, "publicszoneui.service/UserService/info", nil)
}

func (c *SevenNetClient) getClaimExamsWithContext(ctx *MessageContext, studentName, schoolGuid, grade string, startIndex, rows int) map[string]any {
	return c.postService(ctx, "publicszoneui.service/ExamNService/ClaimExams", map[string]string{
		"startIndex": strconv.Itoa(startIndex),
		"rows":       strconv.Itoa(rows),
		"schoolGuid": schoolGuid,
		"grade":      grade,
	})
}

func (c *SevenNetClient) getUnClaimExamsWithContext(ctx *MessageContext, studentName, schoolGuid, grade string) map[string]any {
	return c.postService(ctx, "publicszoneui.service/ExamService/UnclaimExams", map[string]string{
		"studentName": studentName,
		"schoolGuid":  schoolGuid,
		"grade":       grade,
	})
}

func (c *SevenNetClient) claimExamWithContext(ctx *MessageContext, examGuid, studentCode string) map[string]any {
	return c.postService(ctx, "publicszoneui.service/ExamService/ClaimExam", map[string]string{
		"examGuid":    examGuid,
		"studentCode": studentCode,
	})
}

func qtLoginAndSnapshotWithContext(ctx *MessageContext, username, password string) map[string]any {
	client := newSevenNetClient("")
	loginRes := client.loginWithContext(ctx, username, password)
	if loginRes["getSuccess"] != true {
		return map[string]any{"isSuccess": false, "msg": defaultString(asString(loginRes["msg"]), "无报错信息")}
	}
	infoRes := client.getUserInfoWithContext(ctx)
	if infoRes["getSuccess"] != true {
		return map[string]any{"isSuccess": false, "msg": fmt.Sprintf("登录成功，但获取用户信息失败: %s", asString(infoRes["msg"]))}
	}

	userData := asMap(infoRes["data"])
	grade, ok := qtNormalizeGrade(asString(userData["currentGrade"]))
	if !ok {
		grade = asString(userData["currentGrade"])
	}

	school := qtMapSchoolName(asString(userData["schoolName"]))

	return map[string]any{
		"isSuccess": true,
		"token":     client.token,
		"name":      asString(userData["studentName"]),
		"school":    school,
		"grade":     grade,
		"userInfo":  userData,
	}
}

func qtGetUserInfoWithContext(ctx *MessageContext, token string) map[string]any {
	return newSevenNetClient(token).getUserInfoWithContext(ctx)
}

func qtShouldRelogin(response map[string]any) bool {
	if response == nil {
		return false
	}
	msg := asString(response["msg"])
	code := asInt(response["code"])
	return code == 401 ||
		strings.Contains(msg, "已被迫下线") ||
		strings.Contains(msg, "请重新登录") ||
		strings.Contains(msg, "已被顶下线") ||
		strings.Contains(msg, "登录已失效")
}

func qtProfileGrade(userInfo map[string]any) string {
	if grade := asString(userInfo["currentGrade"]); grade != "" {
		return strings.ToUpper(grade)
	}
	return strings.ToUpper(asString(userInfo["grade"]))
}

// qtRequestGrade 把年级转成小程序接口要求的取值（g1/g2/g3）。
func qtRequestGrade(userInfo map[string]any) string {
	raw := strings.TrimSpace(defaultString(asString(userInfo["currentGrade"]), asString(userInfo["grade"])))
	switch strings.ToLower(raw) {
	case "g1", "a10", "高一", "高1":
		return "g1"
	case "g2", "a11", "高二", "高2":
		return "g2"
	case "g3", "a12", "高三", "高3":
		return "g3"
	default:
		return strings.ToLower(raw)
	}
}

func qtProfileStudentName(userInfo map[string]any) string {
	if name := asString(userInfo["studentName"]); name != "" {
		return name
	}
	return asString(userInfo["nickName"])
}

func qtSubjectBaseParams(userInfo, exam map[string]any) map[string]string {
	return map[string]string{
		"examGuid":   asString(exam["examGuid"]),
		"schoolGuid": asString(userInfo["schoolGuid"]),
		"grade":      qtRequestGrade(userInfo),
	}
}

func qtFetchScoreReport(ctx *MessageContext, client *SevenNetClient, base map[string]string, km string) map[string]any {
	params := map[string]string{"km": km}
	for key, value := range base {
		params[key] = value
	}
	return client.postService(ctx, "publicszoneui.service/QuestionNService/ScoreReport", params)
}

// qtFetchSubjectTotal 通过旧版学科统计接口取校内参考人数与等第（任一环节不可用即静默降级）。
func qtFetchSubjectTotal(ctx *MessageContext, client *SevenNetClient, userInfo, exam map[string]any, subject string, subjectCount int) (int, string, bool) {
	ruCode := asString(userInfo["ruCode"])
	schoolGuid := asString(userInfo["schoolGuid"])
	examGuid := asString(exam["examGuid"])
	grade := qtRequestGrade(userInfo)
	if ruCode == "" || schoolGuid == "" || examGuid == "" {
		return 0, "", false
	}
	redirect := client.postService(ctx, "publicszoneui.service/AIErrorBookService/Redirect", map[string]string{
		"ruCode":         ruCode,
		"examGuid":       examGuid,
		"studentCode":    "",
		"schoolGuid":     schoolGuid,
		"examSchoolGuid": schoolGuid,
		"grade":          grade,
		"from":           "1",
	})
	if redirect["getSuccess"] != true {
		return 0, "", false
	}
	studentCode := asString(asMap(redirect["data"])["studentCode"])
	if studentCode == "" {
		return 0, "", false
	}
	res := client.postService(ctx, "publicszoneui.service/QuestionService/SubjectGrade", map[string]string{
		"examGuid":       examGuid,
		"schoolGuid":     schoolGuid,
		"grade":          grade,
		"schoolRuCode":   ruCode,
		"ruCode":         ruCode,
		"examType":       asString(exam["type"]),
		"examSchoolGuid": schoolGuid,
		"subject":        subject,
		"subjectCount":   strconv.Itoa(subjectCount),
		"studentCode":    studentCode,
	})
	if res["getSuccess"] != true {
		return 0, "", false
	}
	report := asMap(asMap(res["data"])["report"])
	if len(report) == 0 {
		return 0, "", false
	}
	return asInt(report["total"]), asString(report["grade"]), true
}

func qtGetClaimExamsWithContext(ctx *MessageContext, token string, userInfo map[string]any, startIndex, rows int) map[string]any {
	client := newSevenNetClient(token)
	return client.getClaimExamsWithContext(ctx, qtProfileStudentName(userInfo), asString(userInfo["schoolGuid"]), qtRequestGrade(userInfo), startIndex, rows)
}

func qtGetUnClaimExamsWithContext(ctx *MessageContext, token string, userInfo map[string]any) map[string]any {
	client := newSevenNetClient(token)
	return client.getUnClaimExamsWithContext(ctx, qtProfileStudentName(userInfo), asString(userInfo["schoolGuid"]), qtRequestGrade(userInfo))
}

func qtClaimExamWithContext(ctx *MessageContext, token, examGuid, studentCode string) map[string]any {
	client := newSevenNetClient(token)
	return client.claimExamWithContext(ctx, examGuid, studentCode)
}

// qtGetQuestionSubjectsWithContext 取考试科目与成绩，并整理成调用方沿用的结构：
// data.subjects[] 含 km / myScore / fullScore / grade / question.asiresponse 等字段。
func qtGetQuestionSubjectsWithContext(ctx *MessageContext, token string, userInfo, exam map[string]any) map[string]any {
	client := newSevenNetClient(token)
	base := qtSubjectBaseParams(userInfo, exam)
	// 总分 ScoreReport 与科目列表互不依赖，并行请求以减少一次串行往返。
	reportCh := make(chan map[string]any, 1)
	go func() {
		reportCh <- qtFetchScoreReport(ctx, newSevenNetClient(token), base, "总分")
	}()
	subRes := client.postService(ctx, "publicszoneui.service/QuestionNService/Subjects", base)
	if subRes["getSuccess"] != true {
		return subRes
	}
	raw := asMap(subRes["data"])

	rows := []any{}
	totalInfo := map[string]any{}
	if rep := <-reportCh; rep["getSuccess"] == true {
		repData := asMap(rep["data"])
		rows = asSlice(repData["km_list"])
		totalInfo = asMap(repData["km_info"])
	}
	rowByKm := make(map[string]map[string]any, len(rows))
	for _, rawRow := range rows {
		row := asMap(rawRow)
		if km := asString(row["km"]); km != "" {
			rowByKm[km] = row
		}
	}

	list := asSlice(raw["list"])
	subjects := make([]any, 0, len(list))
	for _, rawSubject := range list {
		subject := asMap(rawSubject)
		km := asString(subject["km"])
		row := rowByKm[km]
		myScore := asString(row["score"])
		fullScore := asString(row["fullScore"])
		grade := strings.TrimSpace(asString(row["grade"]))
		if grade == "-" || grade == "—" {
			grade = ""
		}
		rating := strings.TrimSpace(asString(row["rating"]))
		absent := km != "总分" && (asInt(row["kmTag"]) == -100 || strings.EqualFold(strings.TrimSpace(myScore), "缺考") || asString(subject["codeDesc"]) == "缺考科目")
		originalScore, originalFull := "", ""
		if absent {
			myScore = "缺考"
			grade = ""
		} else if len(row) > 0 {
			// 赋分科目（化学/生物等）以 fuScore 展示，另保留原始分供详情页说明。
			if asInt(row["isFu"]) == 1 || qtTruthy(row["fuTag"]) {
				fuScore := strings.TrimSpace(asString(row["fuScore"]))
				if fuScore != "" && fuScore != "-" {
					if _, err := strconv.ParseFloat(fuScore, 64); err == nil {
						originalScore = asString(row["score"])
						originalFull = asString(row["fullScore"])
						myScore = fuScore
						fullScore = defaultString(asString(row["fuFullScore"]), fullScore)
					}
				}
			}
		}
		if km == "总分" && len(totalInfo) > 0 {
			myScore = defaultString(asString(totalInfo["score"]), myScore)
			fullScore = defaultString(asString(totalInfo["fullScore"]), fullScore)
			grade = defaultString(asString(totalInfo["grade"]), grade)
			if grade == "-" || grade == "—" {
				grade = ""
			}
		}
		responseGuid := asString(subject["responseGuid"])
		asiResponse := responseGuid
		if km == "总分" {
			asiResponse = ""
		}
		subjects = append(subjects, map[string]any{
			"km":                km,
			"srcKm":             defaultString(asString(subject["srcKm"]), km),
			"myScore":           myScore,
			"fullScore":         fullScore,
			"grade":             grade,
			"rating":            rating,
			"absent":            absent,
			"originalScore":     originalScore,
			"originalFullScore": originalFull,
			"code":              subject["code"],
			"codeDesc":          asString(subject["codeDesc"]),
			"responseGuid":      responseGuid,
			"ai_essay":          subject["ai_essay_report"],
			"question":          map[string]any{"asiresponse": asiResponse},
		})
	}

	data := map[string]any{
		"subjects":     subjects,
		"subjectCount": len(subjects),
		"exam_info":    raw["exam_info"],
		"km_list":      rows,
	}
	return map[string]any{
		"getSuccess": true,
		"code":       subRes["code"],
		"msg":        asString(subRes["msg"]),
		"data":       data,
	}
}

// qtGetQuestionSubjectGradeWithContext 取单科（或总分）成绩：分数来自 ScoreReport，校内参考人数来自 SubjectGrade。
func qtGetQuestionSubjectGradeWithContext(ctx *MessageContext, token string, userInfo, exam map[string]any, subject string, subjectCount int, compareClassAvg int) map[string]any {
	client := newSevenNetClient(token)
	base := qtSubjectBaseParams(userInfo, exam)
	repRes := qtFetchScoreReport(ctx, client, base, subject)
	if repRes["getSuccess"] != true {
		return repRes
	}
	repData := asMap(repRes["data"])
	info := asMap(repData["km_info"])
	rows := asSlice(repData["km_list"])
	myScore := asString(info["score"])
	fullScore := asString(info["fullScore"])
	grade := asString(info["grade"])
	if (myScore == "" || fullScore == "") && len(rows) > 0 {
		row := asMap(rows[0])
		for _, rawRow := range rows {
			candidate := asMap(rawRow)
			if asString(candidate["km"]) == subject {
				row = candidate
				break
			}
		}
		myScore = defaultString(myScore, asString(row["score"]))
		fullScore = defaultString(fullScore, asString(row["fullScore"]))
		grade = defaultString(grade, asString(row["grade"]))
	}

	report := map[string]any{
		"myScore":   myScore,
		"fullScore": fullScore,
		"grade":     grade,
		"total":     0,
	}
	if subject != "" {
		if total, statGrade, ok := qtFetchSubjectTotal(ctx, client, userInfo, exam, subject, subjectCount); ok {
			report["total"] = total
			if grade == "" && statGrade != "" {
				report["grade"] = statGrade
			}
		}
	}
	return map[string]any{
		"getSuccess": true,
		"code":       repRes["code"],
		"msg":        asString(repRes["msg"]),
		"data":       map[string]any{"report": report},
	}
}

func qtGetQuestionAnswerCardURLWithContext(ctx *MessageContext, token string, userInfo, exam, subject map[string]any, isWatermark bool) map[string]any {
	responseGuid := asString(subject["asiResponse"])
	if responseGuid == "" {
		responseGuid = asString(subject["responseGuid"])
	}
	if responseGuid == "" {
		responseGuid = asString(asMap(subject["question"])["asiresponse"])
	}
	if responseGuid == "" {
		return map[string]any{"getSuccess": false, "code": -1, "msg": "缺少作答记录标识，无法获取答题卡"}
	}
	params := qtSubjectBaseParams(userInfo, exam)
	params["responseGuid"] = responseGuid
	params["isWatermark"] = strconv.FormatBool(isWatermark)
	params["schoolRuCode"] = asString(userInfo["ruCode"])
	client := newSevenNetClient(token)
	return client.postService(ctx, "publicszoneui.service/QuestionNService/AnswerCardUrl", params)
}

// qtGetQuestionPaperWithContext 取某科原卷扫描图（平台仅对部分科目提供，data 为 [{subject,imgUrls}]）。
func qtGetQuestionPaperWithContext(ctx *MessageContext, token string, userInfo, exam, subject map[string]any) map[string]any {
	km := asString(subject["km"])
	params := qtSubjectBaseParams(userInfo, exam)
	params["schoolRuCode"] = asString(userInfo["ruCode"])
	params["km"] = km
	params["srcKm"] = defaultString(asString(subject["srcKm"]), km)
	return newSevenNetClient(token).postService(ctx, "publicszoneui.service/QuestionNService/Paper", params)
}

// qtGetQuestionEssayReportWithContext 取某科作文作答切图与得分统计（AIEssayReport）。
func qtGetQuestionEssayReportWithContext(ctx *MessageContext, token string, userInfo, exam, subject map[string]any, publishType string) map[string]any {
	km := asString(subject["km"])
	srcKm := defaultString(asString(subject["srcKm"]), km)
	responseGuid := asString(subject["responseGuid"])
	params := qtSubjectBaseParams(userInfo, exam)
	params["schoolRuCode"] = asString(userInfo["ruCode"])
	params["km"] = km
	params["srcKm"] = srcKm
	params["subject"] = km
	params["srcSubject"] = srcKm
	params["responseGuid"] = responseGuid
	params["asiResponse"] = responseGuid
	params["examPublishType"] = publishType
	return newSevenNetClient(token).postService(ctx, "publicszoneui.service/QuestionNService/AIEssayReport", params)
}

// qtGetQuestionTHDistriWithContext 取某科逐题选项分布（SubjectTHDistri）。
func qtGetQuestionTHDistriWithContext(ctx *MessageContext, token string, userInfo, exam, subject map[string]any, ruleHash string) map[string]any {
	km := asString(subject["km"])
	params := qtSubjectBaseParams(userInfo, exam)
	params["schoolRuCode"] = asString(userInfo["ruCode"])
	params["km"] = km
	params["srcKm"] = defaultString(asString(subject["srcKm"]), km)
	params["ruleHash"] = ruleHash
	params["responseGuid"] = asString(subject["responseGuid"])
	return newSevenNetClient(token).postService(ctx, "publicszoneui.service/QuestionNService/SubjectTHDistri", params)
}

func qtHashDigits(input string) string {
	sum := sha1.Sum([]byte(input))
	value := new(big.Int).SetBytes(sum[:]).Text(10)
	if len(value) >= qtHashDigitsLen {
		return value
	}
	return strings.Repeat("0", qtHashDigitsLen-len(value)) + value
}
