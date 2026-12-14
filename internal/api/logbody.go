package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"
)

const (
	// logBodyLimit 单个请求体最多读取 32KB 用于日志；更大的上传类请求不记录正文。
	logBodyLimit = 32 << 10
	// logRespLimit 响应正文最多缓冲 4KB，避免把音频/大列表整个复制进内存。
	logRespLimit = 4 << 10
	// logSummaryRunes 写入日志与行为监控的摘要长度上限。
	logSummaryRunes = 1500
)

// skipAccessLog 心跳、静态资源、预检请求与查看监控页自身的请求不写访问日志：
// 心跳每 30 秒一次，监控页刷新还会把上一批日志原样带进新日志，形成回声。
func skipAccessLog(r *http.Request) bool {
	p := r.URL.Path
	if p == "/api/public/health" || p == "/favicon.ico" || p == "/robots.txt" {
		return true
	}
	if p == "/api/admin/activity" || p == "/api/admin/logs" {
		return true
	}
	if strings.HasPrefix(p, "/assets/") || strings.HasPrefix(p, "/static/") {
		return true
	}
	return r.Method == http.MethodOptions || r.Method == http.MethodHead
}

// captureRequestBody 读取可记录的请求体并把它复原，供后续 handler 正常解析。
// 只处理 JSON / 文本 / 表单；multipart 上传（音频样本）不记录。
func captureRequestBody(r *http.Request) string {
	query := maskedQuery(r.URL.RawQuery)
	if r.Body == nil || r.Method == http.MethodGet {
		return query
	}
	ct := r.Header.Get("Content-Type")
	if !isTextualRequest(ct) {
		return query
	}
	// 只读取确定不超过上限的请求体；chunked 或大 JSON 直接跳过，
	// 避免把 handler 要用的 body 截断。
	if r.ContentLength <= 0 || r.ContentLength > logBodyLimit {
		return query
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, logBodyLimit+1))
	_ = r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(data))
	if err != nil || len(data) == 0 {
		return query
	}
	truncated := len(data) > logBodyLimit
	if truncated {
		data = data[:logBodyLimit]
	}
	out := sanitizePayload(data, ct, true)
	if truncated {
		out += " …(已截断)"
	}
	if query != "" {
		return out + " ?" + query
	}
	return out
}

// summarizeResponse 把缓冲下来的响应体转成脱敏摘要。非文本响应返回空串。
func summarizeResponse(ct string, body []byte) string {
	if len(body) == 0 {
		return ""
	}
	if !isTextualResponse(ct) {
		return ""
	}
	return sanitizePayload(body, ct, false)
}

func isTextualRequest(ct string) bool {
	ct = strings.ToLower(ct)
	return strings.Contains(ct, "application/json") ||
		strings.HasPrefix(ct, "text/") ||
		strings.Contains(ct, "application/x-www-form-urlencoded")
}

func isTextualResponse(ct string) bool {
	ct = strings.ToLower(ct)
	return strings.Contains(ct, "application/json") || strings.HasPrefix(ct, "text/plain")
}

// sanitizePayload 对 JSON / 表单 / 纯文本做脱敏，输出单行摘要。
func sanitizePayload(raw []byte, ct string, request bool) string {
	ct = strings.ToLower(ct)
	out := strings.TrimSpace(string(raw))

	if strings.Contains(ct, "application/json") {
		var v any
		if err := json.Unmarshal(raw, &v); err == nil {
			v = sanitizeValue(v, request)
			if b, err := json.Marshal(v); err == nil {
				out = string(b)
			}
		}
	} else if strings.Contains(ct, "application/x-www-form-urlencoded") {
		if vals, err := url.ParseQuery(string(raw)); err == nil {
			for k := range vals {
				if isSensitiveKey(k, request) {
					vals.Set(k, "***")
				} else {
					vals.Set(k, truncateText(vals.Get(k), 300))
				}
			}
			out = vals.Encode()
		}
	}
	return truncateText(out, logSummaryRunes)
}

func sanitizeValue(v any, request bool) any {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if isSensitiveKey(k, request) {
				t[k] = "***"
				continue
			}
			t[k] = sanitizeValue(val, request)
		}
		return t
	case []any:
		for i := range t {
			t[i] = sanitizeValue(t[i], request)
		}
		return t
	default:
		return v
	}
}

func maskedQuery(raw string) string {
	if raw == "" {
		return ""
	}
	vals, err := url.ParseQuery(raw)
	if err != nil {
		return truncateText(raw, 500)
	}
	for k := range vals {
		if isSensitiveKey(k, true) {
			vals.Set(k, "***")
		}
	}
	return truncateText(vals.Encode(), 500)
}

var baseSensitiveKeys = map[string]bool{
	"password": true, "passwd": true, "pwd": true, "pass": true,
	"apikey": true, "token": true, "accesstoken": true, "refreshtoken": true,
	"secret": true, "clientsecret": true, "cookie": true, "authorization": true,
	"smtppass": true, "playgroundkey": true, "upstreamkey": true,
	"xhscookie": true, "isttokens": true, "isttoken": true,
	"douyinsidecarkey": true, "fishapikey": true,
}

var requestSensitiveKeys = map[string]bool{
	"code": true, "verifycode": true, "emailcode": true,
	"newpassword": true, "oldpassword": true, "adminpassword": true,
}

func isSensitiveKey(k string, request bool) bool {
	n := strings.ToLower(strings.TrimSpace(k))
	n = strings.NewReplacer("_", "", "-", "", ".", "").Replace(n)
	if baseSensitiveKeys[n] {
		return true
	}
	return request && requestSensitiveKeys[n]
}

func truncateText(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	return string(r[:maxRunes]) + "…"
}
