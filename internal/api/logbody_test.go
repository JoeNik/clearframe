package api

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSanitizePayloadMasksSecrets(t *testing.T) {
	raw := []byte(`{"username":"alice","password":"p@ss","apiKey":"sk-secret",` +
		`"code":"123456","text":"你好","nested":{"token":"tk","keep":1}}`)
	out := sanitizePayload(raw, "application/json", true)
	for _, secret := range []string{"p@ss", "sk-secret", "123456", `"tk"`} {
		if strings.Contains(out, secret) {
			t.Fatalf("敏感值泄露 %q: %s", secret, out)
		}
	}
	for _, keep := range []string{"alice", "你好", `"keep":1`} {
		if !strings.Contains(out, keep) {
			t.Fatalf("普通字段丢失 %q: %s", keep, out)
		}
	}
	if !strings.Contains(out, `"***"`) {
		t.Fatalf("没有脱敏标记: %s", out)
	}
}

func TestMergeKeyLinesKeepsMaskedKey(t *testing.T) {
	oldKey := "abcd-1234-5678-mnop"
	otherKey := "other-key-9999"
	merged := mergeKeyLines("abcd****mnop\nnew-key-zzzz", oldKey+"\n"+otherKey)
	if !strings.Contains(merged, oldKey) {
		t.Fatalf("掩码行没有回填旧 Key: %q", merged)
	}
	if !strings.Contains(merged, "new-key-zzzz") {
		t.Fatalf("新增 Key 丢失: %q", merged)
	}
	if strings.Contains(merged, otherKey) {
		t.Fatalf("未在表单中保留的旧 Key 不应继续存在: %q", merged)
	}
	if strings.Contains(merged, "****") {
		t.Fatalf("合并结果仍含掩码: %q", merged)
	}
}

func TestMaskKeyLines(t *testing.T) {
	masked := maskKeyLines("abcdefghijklmnop\n1234567890abcdef\n")
	lines := strings.Split(masked, "\n")
	if len(lines) != 2 {
		t.Fatalf("空行没有清理: %q", masked)
	}
	for _, line := range lines {
		if !strings.Contains(line, "****") {
			t.Fatalf("没有脱敏: %q", line)
		}
	}
}

func TestSkipAccessLogNoise(t *testing.T) {
	cases := []struct {
		method string
		path   string
		skip   bool
	}{
		{"GET", "/api/public/health", true},
		{"GET", "/assets/app.js", true},
		{"GET", "/favicon.ico", true},
		{"GET", "/api/admin/activity", true},
		{"GET", "/api/tts/ref-voices", false},
		{"POST", "/api/tts/synthesize", false},
	}
	for _, c := range cases {
		req := httptest.NewRequest(c.method, c.path, nil)
		if got := skipAccessLog(req); got != c.skip {
			t.Fatalf("%s %s: 期望 skip=%v，实际 %v", c.method, c.path, c.skip, got)
		}
	}
}
