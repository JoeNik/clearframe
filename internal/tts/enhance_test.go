package tts

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEnhancerOpenAIChat(t *testing.T) {
	var path, auth string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		auth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"message": map[string]any{"content": "[laughing] 你好，今天过得怎么样？"},
			}},
		})
	}))
	defer srv.Close()

	out, err := NewEnhancer(5*time.Second).Rewrite(context.Background(), EnhanceRequest{
		Format:      EnhanceFormatOpenAIChat,
		BaseURL:     srv.URL + "/v1",
		APIKey:      "test-key",
		Model:       "test-model",
		Provider:    "fish",
		Prompt:      "test-prompt",
		Text:        "你好，今天过得怎么样？",
		MaxTokens:   256,
		Temperature: 0.3,
	})
	if err != nil {
		t.Fatalf("Rewrite: %v", err)
	}
	if out != "[laughing] 你好，今天过得怎么样？" {
		t.Fatalf("output = %q", out)
	}
	if path != "/v1/chat/completions" {
		t.Fatalf("path = %q", path)
	}
	if auth != "Bearer test-key" {
		t.Fatalf("auth = %q", auth)
	}
	if body["model"] != "test-model" {
		t.Fatalf("model = %v", body["model"])
	}
	msgs, _ := body["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("messages = %#v", body["messages"])
	}
	first, _ := msgs[0].(map[string]any)
	if first["role"] != "user" || first["content"] != "test-prompt\n\n你好，今天过得怎么样？" {
		t.Fatalf("fish message = %#v", first)
	}
	if body["max_tokens"] != float64(256) {
		t.Fatalf("max_tokens = %#v", body["max_tokens"])
	}
}

func TestEnhancerModelsOpenAI(t *testing.T) {
	var path, auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		auth = r.Header.Get("Authorization")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []any{
				map[string]any{"id": "gpt-a"},
				map[string]any{"id": "gpt-a"},
				map[string]any{"id": "gpt-b"},
			},
		})
	}))
	defer srv.Close()

	models, err := NewEnhancer(5*time.Second).Models(context.Background(), ModelListRequest{
		Format:  EnhanceFormatOpenAIChat,
		BaseURL: srv.URL + "/v1",
		APIKey:  "test-ai-key",
	})
	if err != nil {
		t.Fatalf("Models: %v", err)
	}
	if path != "/v1/models" || auth != "Bearer test-ai-key" {
		t.Fatalf("path/auth = %q / %q", path, auth)
	}
	if len(models) != 2 || models[0] != "gpt-a" || models[1] != "gpt-b" {
		t.Fatalf("models = %#v", models)
	}
}

func TestEnhancerModelsFromPastedEndpoint(t *testing.T) {
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []any{map[string]any{"id": "gpt-a"}},
		})
	}))
	defer srv.Close()

	_, err := NewEnhancer(5*time.Second).Models(context.Background(), ModelListRequest{
		Format:  EnhanceFormatOpenAIChat,
		BaseURL: srv.URL + "/v1/chat/completions",
		APIKey:  "test-key",
	})
	if err != nil {
		t.Fatalf("Models: %v", err)
	}
	if path != "/v1/models" {
		t.Fatalf("path = %q, want /v1/models", path)
	}
}

func TestEnhancerModelsAnthropic(t *testing.T) {
	var path, key, version string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		key = r.Header.Get("x-api-key")
		version = r.Header.Get("anthropic-version")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []any{map[string]any{"id": "claude-a"}},
		})
	}))
	defer srv.Close()

	models, err := NewEnhancer(5*time.Second).Models(context.Background(), ModelListRequest{
		Format:  EnhanceFormatAnthropic,
		BaseURL: srv.URL + "/v1",
		APIKey:  "test-ai-key",
	})
	if err != nil {
		t.Fatalf("Models: %v", err)
	}
	if path != "/v1/models" || key != "test-ai-key" || version != "2023-06-01" {
		t.Fatalf("path/key/version = %q / %q / %q", path, key, version)
	}
	if len(models) != 1 || models[0] != "claude-a" {
		t.Fatalf("models = %#v", models)
	}
}

func TestBuildEnhanceInput(t *testing.T) {
	system, user := buildEnhanceInput("PROMPT：", "台词", "fish")
	if system != "" || user != "PROMPT：\n\n台词" {
		t.Fatalf("fish input = %q / %q", system, user)
	}
	system, user = buildEnhanceInput("PROMPT", "台词", "mimo")
	if system != "PROMPT" || user != "台词" {
		t.Fatalf("mimo input = %q / %q", system, user)
	}
}

func TestEnhancerOpenAIResponses(t *testing.T) {
	var path, auth string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		auth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"output": []any{map[string]any{
				"type": "message",
				"content": []any{map[string]any{
					"type": "output_text",
					"text": "(温柔) 别担心，慢慢来。[轻笑]",
				}},
			}},
		})
	}))
	defer srv.Close()

	base := srv.URL + "/v1/responses"
	out, err := NewEnhancer(5*time.Second).Rewrite(context.Background(), EnhanceRequest{
		Format:      EnhanceFormatOpenAIResponses,
		BaseURL:     base,
		APIKey:      "test-key",
		Model:       "test-model",
		Provider:    "mimo",
		Prompt:      "test-prompt",
		Text:        "别担心，慢慢来。",
		MaxTokens:   512,
		Temperature: 0.2,
	})
	if err != nil {
		t.Fatalf("Rewrite: %v", err)
	}
	if out != "(温柔) 别担心，慢慢来。[轻笑]" {
		t.Fatalf("output = %q", out)
	}
	if path != "/v1/responses" {
		t.Fatalf("path = %q", path)
	}
	if auth != "Bearer test-key" {
		t.Fatalf("auth = %q", auth)
	}
	if body["instructions"] != "test-prompt" || body["input"] != "别担心，慢慢来。" {
		t.Fatalf("body = %#v", body)
	}
	if body["max_output_tokens"] != float64(512) {
		t.Fatalf("max_output_tokens = %#v", body["max_output_tokens"])
	}
}

// 推理模型的 output 里可能同时有 reasoning 条目和最终 message；只取最终
// 文本，否则会把原文和改写结果拼在一起，合成时连读两遍。
func TestEnhancerOpenAIResponsesSkipsReasoningAndDuplicateFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"output": []any{
				map[string]any{
					"type": "reasoning",
					"content": []any{map[string]any{
						"type": "text", "text": "用户要我把别担心，慢慢来。加上语气标签。",
					}},
				},
				map[string]any{
					"type": "message",
					"text": "(温柔) 别担心，慢慢来。",
					"content": []any{map[string]any{
						"type": "output_text", "text": "(温柔) 别担心，慢慢来。",
					}},
				},
			},
		})
	}))
	defer srv.Close()

	out, err := NewEnhancer(5*time.Second).Rewrite(context.Background(), EnhanceRequest{
		Format:   EnhanceFormatOpenAIResponses,
		BaseURL:  srv.URL + "/v1",
		APIKey:   "test-key",
		Model:    "test-model",
		Provider: "mimo",
		Prompt:   "test-prompt",
		Text:     "别担心，慢慢来。",
	})
	if err != nil {
		t.Fatalf("Rewrite: %v", err)
	}
	if out != "(温柔) 别担心，慢慢来。" {
		t.Fatalf("output = %q", out)
	}
}

func TestEnhancedTextRepeats(t *testing.T) {
	cases := []struct {
		name     string
		original string
		enhanced string
		want     bool
	}{
		{"single copy", "这句要压低声音。", "(温柔 压低声音)这句要压低声音。", false},
		{"plain duplicate", "这句要压低声音。", "[温柔]这句要压低声音。[温柔]这句要压低声音。", true},
		{"tag split duplicate", "这句要压低声音。", "[温柔]这句要[slow]压低[/slow]声音。\n[温柔]这句要压低声音。", true},
		{"altered second copy", "今天天气真好。", "(欢快)今天天气真好。(欢快)今天天气真好呀。", true},
		{"legit repeat kept once", "重复重复重复重复。", "(平静)重复重复重复重复。", false},
		{"short text", "好", "好，好，好。", false},
	}
	for _, tc := range cases {
		if got := EnhancedTextRepeats(tc.original, tc.enhanced); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestEnhancedTextKeepsOriginal(t *testing.T) {
	cases := []struct {
		name     string
		original string
		enhanced string
		want     bool
	}{
		{"prefix tag", "这句要压低声音。", "[轻声]这句要压低声音。", true},
		{"local tags", "这句要压低声音。", "这句要<slow>压低</slow>声音。", true},
		{"punctuation change", "这句要压低声音。", "[轻声]这句要压低声音！", true},
		{"rewritten word", "这句要压低声音。", "[轻声]这句话要小声说。", false},
		{"added words", "这句要压低声音。", "[轻声]这句要压低声音，别让人听见。", false},
		{"repeated text", "这句要压低声音。", "[轻声]这句要压低声音。[轻声]这句要压低声音。", false},
		{"plain text", "这句要压低声音。", "这句要压低声音。", true},
	}
	for _, tc := range cases {
		if got := EnhancedTextKeepsOriginal(tc.original, tc.enhanced); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestBuildToneTagPromptKeepsTextAndTone(t *testing.T) {
	fish := BuildToneTagPrompt("fish", "声音欢快 元气满满，尾音拉长")
	if !strings.Contains(fish, "声音欢快 元气满满，尾音拉长") {
		t.Fatalf("fish prompt missing tone: %s", fish)
	}
	if !strings.Contains(fish, "禁止改写") || !strings.Contains(fish, "<slow>") {
		t.Fatalf("fish prompt missing tag-only rules: %s", fish)
	}
	if strings.Contains(fish, "结合语境") || strings.Contains(fish, "情绪转折") {
		t.Fatalf("fish prompt must not carry creative rewriting rules: %s", fish)
	}

	mimo := BuildToneTagPrompt("mimo", "压低声音\n尾音拉长")
	if !strings.Contains(mimo, "压低声音 尾音拉长") {
		t.Fatalf("mimo prompt should keep the tone on one line: %q", mimo)
	}
	if !strings.Contains(mimo, "半角圆括号") || !strings.Contains(mimo, "原文逐字") {
		t.Fatalf("mimo prompt missing tag-only rules: %s", mimo)
	}
}

func TestEnhancerAnthropicMessages(t *testing.T) {
	var path, key, version string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		key = r.Header.Get("x-api-key")
		version = r.Header.Get("anthropic-version")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"content": []any{
				map[string]any{"type": "thinking", "thinking": "hidden"},
				map[string]any{"type": "text", "text": "[whisper] 只告诉你一个人。"},
			},
		})
	}))
	defer srv.Close()

	out, err := NewEnhancer(5*time.Second).Rewrite(context.Background(), EnhanceRequest{
		Format:      EnhanceFormatAnthropic,
		BaseURL:     srv.URL + "/v1",
		APIKey:      "claude-key",
		Model:       "claude-test",
		Provider:    "fish",
		Prompt:      "test-prompt",
		Text:        "只告诉你一个人。",
		MaxTokens:   128,
		Temperature: 0.1,
	})
	if err != nil {
		t.Fatalf("Rewrite: %v", err)
	}
	if out != "[whisper] 只告诉你一个人。" {
		t.Fatalf("output = %q", out)
	}
	if path != "/v1/messages" {
		t.Fatalf("path = %q", path)
	}
	if key != "claude-key" {
		t.Fatalf("x-api-key = %q", key)
	}
	if version != "2023-06-01" {
		t.Fatalf("anthropic-version = %q", version)
	}
	if body["system"] != nil {
		t.Fatalf("fish anthropic system = %#v", body["system"])
	}
	msgs, _ := body["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("messages = %#v", body["messages"])
	}
	first, _ := msgs[0].(map[string]any)
	if first["role"] != "user" || first["content"] != "test-prompt\n\n只告诉你一个人。" {
		t.Fatalf("fish anthropic message = %#v", first)
	}
}

func TestEnhancerCleansFenceAndRejectsNoTag(t *testing.T) {
	content := "```text\n[whisper] 你好\n```"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{
				"message": map[string]any{"content": content},
			}},
		})
	}))
	defer srv.Close()

	out, err := NewEnhancer(5*time.Second).Rewrite(context.Background(), EnhanceRequest{
		Format: EnhanceFormatOpenAIChat, BaseURL: srv.URL, Model: "m",
		Provider: "fish", Prompt: "p", Text: "你好", MaxTokens: 64, Temperature: 0.4,
	})
	if err != nil {
		t.Fatalf("Rewrite: %v", err)
	}
	if out != "[whisper] 你好" {
		t.Fatalf("cleaned output = %q", out)
	}

	content = "你好，这是一段没有标签的改写。"
	if _, err := NewEnhancer(5*time.Second).Rewrite(context.Background(), EnhanceRequest{
		Format: EnhanceFormatOpenAIChat, BaseURL: srv.URL, Model: "m",
		Provider: "fish", Prompt: "p", Text: "你好", MaxTokens: 64, Temperature: 0.4,
	}); err == nil || !strings.Contains(err.Error(), "标签") {
		t.Fatalf("expected no-tag error, got %v", err)
	}
}

func TestHasPerformanceTag(t *testing.T) {
	cases := []struct {
		provider string
		text     string
		want     bool
	}{
		{"fish", "[whisper] 你好", true},
		{"fish", "<whisper>你好</whisper>", true},
		{"fish", "<slow><soft>不要……</soft></slow>", true},
		{"fish", "（轻声）你好", false},
		{"fish", "[] 你好", false},
		{"fish", "<> 你好", false},
		{"mimo", "（温柔 稍慢）你好", true},
		{"mimo", "(轻笑) 你好", true},
		{"mimo", "[轻笑] 你好", true},
		{"mimo", "你好", false},
		{"mimo", "（）你好", false},
	}
	for _, c := range cases {
		if got := hasPerformanceTag(c.text, c.provider); got != c.want {
			t.Fatalf("hasPerformanceTag(%q, %q) = %v, want %v", c.text, c.provider, got, c.want)
		}
	}
}

func TestEnhancerHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{"message": "invalid api key"},
		})
	}))
	defer srv.Close()

	_, err := NewEnhancer(5*time.Second).Rewrite(context.Background(), EnhanceRequest{
		Format: EnhanceFormatOpenAIChat, BaseURL: srv.URL, APIKey: "bad",
		Model: "m", Provider: "fish", Prompt: "p", Text: "你好", MaxTokens: 64, Temperature: 0.4,
	})
	if err == nil {
		t.Fatal("expected error")
	}
	var httpErr *EnhanceHTTPError
	if !errors.As(err, &httpErr) {
		t.Fatalf("error type = %T, want *EnhanceHTTPError", err)
	}
	if httpErr.Status != http.StatusUnauthorized || !strings.Contains(httpErr.Message, "invalid api key") {
		t.Fatalf("http error = %#v", httpErr)
	}
}
