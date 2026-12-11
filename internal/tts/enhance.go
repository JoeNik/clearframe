package tts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

// AI 标签增强支持的供应商协议。前端与后台配置沿用这三个值。
const (
	EnhanceFormatOpenAIChat      = "openai_chat"
	EnhanceFormatOpenAIResponses = "openai_responses"
	EnhanceFormatAnthropic       = "anthropic_messages"
)

const enhanceMaxResponseBytes = 8 << 20

// EnhanceRequest 一次文本标签增强请求。
type EnhanceRequest struct {
	Format      string
	BaseURL     string
	APIKey      string
	Model       string
	Provider    string // fish | mimo，用于校验返回文本确实带上了对应标签
	Prompt      string
	Text        string
	MaxTokens   int
	Temperature float64
	// SkipTagCheck 为 true 时跳过表演标签校验，用于台语改写等纯文本改写任务。
	SkipTagCheck bool
}

// ModelListRequest 拉取供应商模型列表所需的连接信息。
type ModelListRequest struct {
	Format  string
	BaseURL string
	APIKey  string
}

// Enhancer 调用第三方 AI 供应商，把原始文本改写成带表演标签的文本。
type Enhancer struct {
	HTTP *http.Client
}

// NewEnhancer 构造客户端。超时同时由调用方 context 控制，避免单次标注拖住合成。
func NewEnhancer(timeout time.Duration) *Enhancer {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &Enhancer{HTTP: &http.Client{Timeout: timeout}}
}

type enhanceMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type openAIChatRequest struct {
	Model       string           `json:"model"`
	Messages    []enhanceMessage `json:"messages"`
	Temperature float64          `json:"temperature"`
	MaxTokens   int              `json:"max_tokens,omitempty"`
	Stream      bool             `json:"stream"`
}

type openAIResponsesRequest struct {
	Model           string  `json:"model"`
	Instructions    string  `json:"instructions,omitempty"`
	Input           string  `json:"input"`
	Temperature     float64 `json:"temperature"`
	MaxOutputTokens int     `json:"max_output_tokens,omitempty"`
}

type anthropicMessagesRequest struct {
	Model       string           `json:"model"`
	System      string           `json:"system,omitempty"`
	Messages    []enhanceMessage `json:"messages"`
	MaxTokens   int              `json:"max_tokens"`
	Temperature float64          `json:"temperature"`
}

// EnhanceHTTPError 第三方 AI 返回的非 2xx 错误。
type EnhanceHTTPError struct {
	Status  int
	Message string
}

func (e *EnhanceHTTPError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("AI 供应商返回 %d：%s", e.Status, e.Message)
	}
	return fmt.Sprintf("AI 供应商返回 %d", e.Status)
}

// Rewrite 调用配置的 AI 协议，返回带标签的完整文本。
// 任何失败都返回错误，由调用方决定是否回落到原文（合成链路始终 fail-open）。
func (e *Enhancer) Rewrite(ctx context.Context, req EnhanceRequest) (string, error) {
	req.Format = strings.ToLower(strings.TrimSpace(req.Format))
	req.BaseURL = strings.TrimSpace(req.BaseURL)
	req.Model = strings.TrimSpace(req.Model)
	req.Provider = strings.ToLower(strings.TrimSpace(req.Provider))
	req.Prompt = strings.TrimSpace(req.Prompt)
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return "", errors.New("待增强文本为空")
	}
	if req.Prompt == "" {
		return "", errors.New("AI 标签增强提示词为空")
	}
	if req.Model == "" {
		return "", errors.New("尚未配置 AI 模型")
	}
	base, err := normalizeEnhanceBaseURL(req.BaseURL)
	if err != nil {
		return "", err
	}
	if req.MaxTokens <= 0 {
		req.MaxTokens = 4096
	}
	client := e.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}

	system, user := buildEnhanceInput(req.Prompt, text, req.Provider)
	requireTags := !req.SkipTagCheck
	var payload []byte
	switch req.Format {
	case EnhanceFormatOpenAIChat:
		messages := make([]enhanceMessage, 0, 2)
		if system != "" {
			messages = append(messages, enhanceMessage{Role: "system", Content: system})
		}
		messages = append(messages, enhanceMessage{Role: "user", Content: user})
		body := openAIChatRequest{
			Model:       req.Model,
			Messages:    messages,
			Temperature: req.Temperature,
			MaxTokens:   req.MaxTokens,
		}
		payload, err = e.postJSON(ctx, client, enhanceEndpoint(base, "/chat/completions"),
			map[string]string{"Authorization": "Bearer " + req.APIKey}, body)
		if err != nil {
			return "", err
		}
		return parseOpenAIChatText(payload, req.Provider, requireTags)

	case EnhanceFormatOpenAIResponses:
		body := openAIResponsesRequest{
			Model:           req.Model,
			Instructions:    system,
			Input:           user,
			Temperature:     req.Temperature,
			MaxOutputTokens: req.MaxTokens,
		}
		payload, err = e.postJSON(ctx, client, enhanceEndpoint(base, "/responses"),
			map[string]string{"Authorization": "Bearer " + req.APIKey}, body)
		if err != nil {
			return "", err
		}
		return parseOpenAIResponsesText(payload, req.Provider, requireTags)

	case EnhanceFormatAnthropic:
		body := anthropicMessagesRequest{
			Model:       req.Model,
			System:      system,
			Messages:    []enhanceMessage{{Role: "user", Content: user}},
			MaxTokens:   req.MaxTokens,
			Temperature: req.Temperature,
		}
		payload, err = e.postJSON(ctx, client, enhanceEndpoint(base, "/messages"),
			map[string]string{
				"x-api-key":         req.APIKey,
				"anthropic-version": "2023-06-01",
			}, body)
		if err != nil {
			return "", err
		}
		return parseAnthropicText(payload, req.Provider, requireTags)

	default:
		return "", errors.New("未知的 AI 供应商协议")
	}
}

// Models 拉取供应商模型列表。OpenAI 兼容接口和 Anthropic 都使用
// GET {base}/models，只是鉴权头不同。返回值去重后按供应商顺序排列。
func (e *Enhancer) Models(ctx context.Context, req ModelListRequest) ([]string, error) {
	req.Format = strings.ToLower(strings.TrimSpace(req.Format))
	req.BaseURL = strings.TrimSpace(req.BaseURL)
	base, err := normalizeEnhanceBaseURL(req.BaseURL)
	if err != nil {
		return nil, err
	}
	client := e.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	headers := map[string]string{}
	switch req.Format {
	case EnhanceFormatAnthropic:
		if strings.TrimSpace(req.APIKey) != "" {
			headers["x-api-key"] = req.APIKey
		}
		headers["anthropic-version"] = "2023-06-01"
	case EnhanceFormatOpenAIResponses, EnhanceFormatOpenAIChat:
		if strings.TrimSpace(req.APIKey) != "" {
			headers["Authorization"] = "Bearer " + req.APIKey
		}
	default:
		return nil, errors.New("未知的 AI 供应商协议")
	}
	payload, err := e.getJSON(ctx, client, enhanceEndpoint(base, "/models"), headers)
	if err != nil {
		return nil, err
	}
	return parseEnhanceModels(payload)
}

func parseEnhanceModels(payload []byte) ([]string, error) {
	var out struct {
		Data   []json.RawMessage `json:"data"`
		Models []json.RawMessage `json:"models"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, errors.New("AI 供应商返回了无法解析的模型列表")
	}
	raw := out.Data
	if len(raw) == 0 {
		raw = out.Models
	}
	if len(raw) == 0 {
		var arr []json.RawMessage
		if json.Unmarshal(payload, &arr) == nil {
			raw = arr
		}
	}
	seen := make(map[string]bool, len(raw))
	models := make([]string, 0, len(raw))
	for _, item := range raw {
		id := modelID(item)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		models = append(models, id)
		if len(models) >= 1000 {
			break
		}
	}
	return models, nil
}

func modelID(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var obj struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Model string `json:"model"`
	}
	if json.Unmarshal(raw, &obj) != nil {
		return ""
	}
	if strings.TrimSpace(obj.ID) != "" {
		return strings.TrimSpace(obj.ID)
	}
	if strings.TrimSpace(obj.Model) != "" {
		return strings.TrimSpace(obj.Model)
	}
	return strings.TrimSpace(obj.Name)
}

// buildEnhanceInput FishAudio 的提示词以“请为下面这句台词生成表演文本：”
// 收尾，台词必须直接追加在提示词末尾；MiMo 继续使用 system + user 分离。
func buildEnhanceInput(prompt, text, provider string) (system, user string) {
	if provider == "fish" {
		return "", prompt + "\n\n" + text
	}
	return prompt, text
}

func normalizeEnhanceBaseURL(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return "", errors.New("尚未配置 AI 接口地址")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("AI 接口地址无效，请填写完整的 http(s) 地址")
	}
	// 允许直接粘贴完整端点：去掉协议路径后缀后统一按 Base URL 拼接。
	lower := strings.ToLower(raw)
	for _, suffix := range []string{"/chat/completions", "/responses", "/messages", "/models"} {
		if strings.HasSuffix(lower, suffix) {
			raw = strings.TrimRight(raw[:len(raw)-len(suffix)], "/")
			break
		}
	}
	return raw, nil
}

func enhanceEndpoint(base, suffix string) string {
	base = strings.TrimRight(base, "/")
	if strings.HasSuffix(base, suffix) {
		return base
	}
	return base + suffix
}

func (e *Enhancer) postJSON(ctx context.Context, client *http.Client, endpoint string,
	headers map[string]string, body any) ([]byte, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("构造 AI 请求失败: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	for k, v := range headers {
		if strings.TrimSpace(v) != "" {
			httpReq.Header.Set(k, v)
		}
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, errors.New("AI 标签增强响应超时")
		}
		return nil, fmt.Errorf("请求 AI 供应商失败: %v", err)
	}
	defer resp.Body.Close()
	return readEnhanceResponse(resp)
}

func (e *Enhancer) getJSON(ctx context.Context, client *http.Client, endpoint string,
	headers map[string]string) ([]byte, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("构造 AI 请求失败: %w", err)
	}
	httpReq.Header.Set("Accept", "application/json")
	for k, v := range headers {
		if strings.TrimSpace(v) != "" {
			httpReq.Header.Set(k, v)
		}
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, errors.New("AI 供应商响应超时")
		}
		return nil, fmt.Errorf("请求 AI 供应商失败: %v", err)
	}
	defer resp.Body.Close()
	return readEnhanceResponse(resp)
}

func readEnhanceResponse(resp *http.Response) ([]byte, error) {
	payload, err := io.ReadAll(io.LimitReader(resp.Body, enhanceMaxResponseBytes+1))
	if err != nil {
		return nil, errors.New("读取 AI 供应商响应失败")
	}
	if len(payload) > enhanceMaxResponseBytes {
		return nil, errors.New("AI 供应商响应过大")
	}
	if resp.StatusCode >= 400 {
		msg := extractEnhanceError(payload)
		if msg == "" {
			msg = strings.TrimSpace(string(payload))
			if utf8.RuneCountInString(msg) > 220 {
				msg = string([]rune(msg)[:220])
			}
		}
		return nil, &EnhanceHTTPError{Status: resp.StatusCode, Message: msg}
	}
	return payload, nil
}

func extractEnhanceError(payload []byte) string {
	var e struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal(payload, &e) != nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if len(e.Error) == 0 || string(e.Error) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(e.Error, &s) == nil {
		return s
	}
	var obj struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(e.Error, &obj) == nil {
		return obj.Message
	}
	return ""
}

func parseOpenAIChatText(payload []byte, provider string, requireTags bool) (string, error) {
	var out struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
				Refusal string          `json:"refusal"`
			} `json:"message"`
		} `json:"choices"`
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return "", errors.New("AI 供应商返回了无法解析的内容")
	}
	if len(out.Choices) == 0 {
		if msg := extractEnhanceError(payload); msg != "" {
			return "", errors.New(msg)
		}
		return "", errors.New("AI 供应商没有返回文本")
	}
	msg := out.Choices[0].Message
	var text string
	if json.Unmarshal(msg.Content, &text) == nil {
		return finalizeEnhancedText(text, provider, requireTags)
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(msg.Content, &parts) == nil {
		var b strings.Builder
		for _, p := range parts {
			if p.Type == "text" || p.Type == "output_text" {
				b.WriteString(p.Text)
			}
		}
		if strings.TrimSpace(b.String()) != "" {
			return finalizeEnhancedText(b.String(), provider, requireTags)
		}
	}
	if strings.TrimSpace(msg.Refusal) != "" {
		return "", errors.New("AI 供应商拒绝了本次标签增强")
	}
	return "", errors.New("AI 供应商没有返回可用文本")
}

func parseOpenAIResponsesText(payload []byte, provider string, requireTags bool) (string, error) {
	var out struct {
		OutputText string `json:"output_text"`
		Output     []struct {
			Type    string `json:"type"`
			Text    string `json:"text"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return "", errors.New("AI 供应商返回了无法解析的内容")
	}
	if strings.TrimSpace(out.OutputText) != "" {
		return finalizeEnhancedText(out.OutputText, provider, requireTags)
	}
	var b strings.Builder
	for _, item := range out.Output {
		if item.Type == "output_text" && item.Text != "" {
			b.WriteString(item.Text)
		}
		for _, p := range item.Content {
			if p.Type == "output_text" || p.Type == "text" {
				b.WriteString(p.Text)
			}
		}
	}
	if strings.TrimSpace(b.String()) == "" {
		if msg := extractEnhanceError(payload); msg != "" {
			return "", errors.New(msg)
		}
		return "", errors.New("AI 供应商没有返回可用文本")
	}
	return finalizeEnhancedText(b.String(), provider, requireTags)
}

func parseAnthropicText(payload []byte, provider string, requireTags bool) (string, error) {
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return "", errors.New("AI 供应商返回了无法解析的内容")
	}
	var b strings.Builder
	for _, block := range out.Content {
		if block.Type == "text" && block.Text != "" {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(block.Text)
		}
	}
	if strings.TrimSpace(b.String()) == "" {
		if msg := extractEnhanceError(payload); msg != "" {
			return "", errors.New(msg)
		}
		return "", errors.New("AI 供应商没有返回可用文本")
	}
	return finalizeEnhancedText(b.String(), provider, requireTags)
}

func finalizeEnhancedText(raw, provider string, requireTags bool) (string, error) {
	text := cleanEnhancedText(raw)
	if text == "" {
		return "", errors.New("AI 供应商返回了空文本")
	}
	if utf8.RuneCountInString(text) > 20000 {
		return "", errors.New("AI 返回文本过长")
	}
	if requireTags && !hasPerformanceTag(text, provider) {
		return "", errors.New("AI 返回的文本没有包含可用的表演标签")
	}
	return text, nil
}

func cleanEnhancedText(raw string) string {
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "\ufeff"))
	if strings.HasPrefix(s, "```") {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
		s = strings.TrimSpace(s)
		if strings.HasSuffix(s, "```") {
			s = strings.TrimSpace(strings.TrimSuffix(s, "```"))
		}
	}
	return strings.TrimSpace(s)
}

// hasPerformanceTag 只做轻量校验：Fish 必须有方括号或尖括号标签；MiMo 接受
// 半角/全角圆括号或方括号标签。这样模型输出无标签文本时，合成会自动回落到原文。
func hasPerformanceTag(text, provider string) bool {
	switch provider {
	case "fish":
		return hasBracketTag(text, '[', ']') || hasBracketTag(text, '<', '>')
	case "mimo":
		return hasBracketTag(text, '[', ']') || hasBracketTag(text, '(', ')') || hasBracketTag(text, '（', '）')
	default:
		return true
	}
}

func hasBracketTag(text string, open, close rune) bool {
	inside := false
	content := 0
	for _, r := range text {
		switch {
		case r == open && !inside:
			inside = true
			content = 0
		case r == close && inside:
			if content > 0 {
				return true
			}
			inside = false
		case inside:
			content++
		}
	}
	return false
}
