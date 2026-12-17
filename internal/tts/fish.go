package tts

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// FishClient FishAudio 语音客户端。
// 文档：https://docs.fish.audio/api-reference
type FishClient struct {
	BaseURL string
	// APIKey 兼容旧调用，多 Key 时保存第一个；实际请求使用 APIKeys。
	APIKey  string
	APIKeys []string
	HTTP    *http.Client
	// Rotator 跨请求轮询 Key；为 nil 时按 APIKeys 顺序逐个尝试。
	Rotator *KeyRotator
}

// NewFish 构造 FishAudio 客户端。apiKey 支持换行/逗号分隔的多个 Key，
// 额度耗尽的 Key 会在后续请求中被自动跳过。超时统一由调用方 context 控制，
// 因为音色模型创建（含 ASR）耗时明显长于普通合成。
func NewFish(baseURL, apiKey string) *FishClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "https://api.fish.audio"
	}
	keys := SplitKeys(apiKey)
	first := ""
	if len(keys) > 0 {
		first = keys[0]
	}
	return &FishClient{
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		APIKey:  first,
		APIKeys: keys,
		HTTP:    &http.Client{},
	}
}

// FishHTTPError FishAudio 返回的非 2xx 错误
type FishHTTPError struct {
	Status  int
	Message string
}

func (e *FishHTTPError) Error() string {
	switch e.Status {
	case http.StatusUnauthorized:
		return "FishAudio 鉴权失败，请检查 API Key"
	case http.StatusPaymentRequired:
		return "FishAudio API 余额不足；创建自定义音色与文字设计需要付费额度。已有音色可改用 s3-pro-free / s2.1-pro-free 合成，或充值后重试"
	case http.StatusTooManyRequests:
		return "FishAudio 请求过于频繁，请稍后再试"
	case http.StatusNotFound:
		return "FishAudio 音色模型不存在或已被删除"
	}
	if e.Message != "" {
		return fmt.Sprintf("FishAudio 返回 %d：%s", e.Status, e.Message)
	}
	return fmt.Sprintf("FishAudio 返回 %d", e.Status)
}

func (c *FishClient) ensureKey() error {
	if len(c.APIKeys) == 0 {
		return errors.New("尚未配置 FishAudio API Key，请前往管理端「音色工坊」设置")
	}
	return nil
}

// orderedKeys 返回本次请求的 Key 尝试顺序。Rotator 跨请求轮转，
// 并优先返回未冷却的 Key；没有 Rotator 时保持配置顺序。
func (c *FishClient) orderedKeys() []string {
	if c.Rotator == nil {
		return c.APIKeys
	}
	c.Rotator.SetKeys(c.APIKeys)
	if keys := c.Rotator.Order(); len(keys) > 0 {
		return keys
	}
	return c.APIKeys
}

func (c *FishClient) do(ctx context.Context, method, path string, body io.Reader, contentType string, extra map[string]string) ([]byte, error) {
	if err := c.ensureKey(); err != nil {
		return nil, err
	}
	// 多 Key 重试需要可重复读取的请求体；统一先读入内存。
	var raw []byte
	if body != nil {
		var err error
		raw, err = io.ReadAll(body)
		if err != nil {
			return nil, fmt.Errorf("读取 FishAudio 请求体失败: %w", err)
		}
	}

	keys := c.orderedKeys()
	var lastErr error
	for i, key := range keys {
		payload, retry, err := c.doOnce(ctx, key, method, path, raw, contentType, extra)
		if err == nil {
			return payload, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
		status := 0
		var fe *FishHTTPError
		if errors.As(err, &fe) {
			status = fe.Status
		}
		cooldown := c.Rotator.Fail(key, status)
		// 只记录 Key 序号与冷却时长，不打印 Key 本身。
		log.Printf("[tts] FishAudio Key #%d 不可用（冷却 %s）: %v", i+1, cooldown, err)
	}
	if lastErr != nil && len(keys) > 1 {
		return nil, fmt.Errorf("%w（已尝试 %d 个 Key）", lastErr, len(keys))
	}
	if lastErr == nil {
		lastErr = errors.New("FishAudio 请求失败")
	}
	return nil, lastErr
}

// doOnce 用指定 Key 发一次请求。retry 表示该错误适合换下一个 Key 重试
// （鉴权失败、额度不足、无权限、限流）。
func (c *FishClient) doOnce(ctx context.Context, key, method, path string, raw []byte, contentType string, extra map[string]string) ([]byte, bool, error) {
	var reader io.Reader
	if raw != nil {
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reader)
	if err != nil {
		return nil, false, fmt.Errorf("构造 FishAudio 请求失败: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range extra {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, false, errors.New("FishAudio 响应超时，请缩短文本后重试")
		}
		return nil, false, fmt.Errorf("请求 FishAudio 失败: %v", err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, false, errors.New("读取 FishAudio 响应失败")
	}
	if resp.StatusCode >= 400 {
		msg := ""
		var e struct {
			Message string `json:"message"`
			Error   any    `json:"error"`
		}
		if json.Unmarshal(payload, &e) == nil {
			msg = e.Message
			if msg == "" {
				if m, ok := e.Error.(string); ok {
					msg = m
				} else if m, ok := e.Error.(map[string]any); ok {
					if s, ok := m["message"].(string); ok {
						msg = s
					}
				}
			}
		}
		if msg == "" {
			msg = strings.TrimSpace(string(payload))
			if len([]rune(msg)) > 200 {
				msg = string([]rune(msg)[:200])
			}
		}
		retry := resp.StatusCode == http.StatusUnauthorized ||
			resp.StatusCode == http.StatusPaymentRequired ||
			resp.StatusCode == http.StatusForbidden ||
			resp.StatusCode == http.StatusTooManyRequests
		return nil, retry, &FishHTTPError{Status: resp.StatusCode, Message: msg}
	}
	return payload, false, nil
}

// fishTransient 判断 FishAudio 错误是否属于可重试的临时故障。
// 官方把 500/502/503/504 归为 upstream_unavailable / upstream_timeout，
// 建议指数退避后重试；参数与额度错误不在此列。
func fishTransient(err error) bool {
	var fe *FishHTTPError
	if !errors.As(err, &fe) {
		return false
	}
	switch fe.Status {
	case http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// doWithRetry 对临时性的 5xx 做有限次退避重试。请求体已读入内存，
// 每次重试都会重新构造 reader，避免 body 被消费后无法重发。
func (c *FishClient) doWithRetry(ctx context.Context, method, path string, body []byte,
	contentType string, extra map[string]string) ([]byte, error) {
	delays := []time.Duration{300 * time.Millisecond, 900 * time.Millisecond}
	var lastErr error
	for attempt := 0; attempt <= len(delays); attempt++ {
		payload, err := c.do(ctx, method, path, bytes.NewReader(body), contentType, extra)
		if err == nil {
			return payload, nil
		}
		lastErr = err
		if !fishTransient(err) || attempt == len(delays) {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delays[attempt]):
		}
	}
	return nil, lastErr
}

// Synthesize 合成语音。refID 为空时使用 FishAudio 默认音色；model 为请求头中的模型名。
// speed 为语速倍率（0.5–2.0，0 或 1 表示默认语速）。输出固定为 WAV。
func (c *FishClient) Synthesize(ctx context.Context, text, refID, model string, speed float64) ([]byte, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("合成文本不能为空")
	}
	body := map[string]any{
		"text":      text,
		"format":    "wav",
		"normalize": true,
	}
	if refID != "" {
		body["reference_id"] = refID
	}
	// FishAudio 通过 prosody.speed 控制语速；不传时服务端默认 1.0。
	if speed > 0 && speed != 1 {
		if speed < 0.5 {
			speed = 0.5
		}
		if speed > 2 {
			speed = 2
		}
		body["prosody"] = map[string]any{"speed": speed}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	audio, err := c.doWithRetry(ctx, http.MethodPost, "/v1/tts", raw, "application/json",
		map[string]string{"model": model})
	if err != nil {
		return nil, err
	}
	if len(audio) < 44 {
		return nil, errors.New("FishAudio 未返回有效音频")
	}
	return audio, nil
}

// FishVoiceDesignRequest 文字设计音色请求。
// 参考 FishAudio 官方 /v1/voice-design：instruction 描述音色，
// reference_text 是生成试听样本要朗读的文字，language 使用 BCP-47（如 zh）。
type FishVoiceDesignRequest struct {
	Instruction   string
	ReferenceText string
	Language      string
	N             int
	Speed         float64
	Seed          *int
}

// FishVoiceDesignCandidate 一个设计候选（Audio 已包装为 WAV）。
type FishVoiceDesignCandidate struct {
	ID         string
	Index      int
	Audio      []byte
	SampleRate int
	DurationMs int
	Text       string
	Language   string
}

// DesignVoice 调用 FishAudio 文字设计音色接口。
// 接口返回 base64 编码的裸 PCM，这里立即包装成标准 WAV 再交给上层。
func (c *FishClient) DesignVoice(ctx context.Context, in FishVoiceDesignRequest) ([]FishVoiceDesignCandidate, error) {
	if err := c.ensureKey(); err != nil {
		return nil, err
	}
	instruction := strings.TrimSpace(in.Instruction)
	if instruction == "" {
		return nil, errors.New("请填写音色描述")
	}
	if len([]rune(instruction)) > 600 {
		instruction = string([]rune(instruction)[:600])
	}
	n := in.N
	if n <= 0 {
		n = 1
	}
	if n > 4 {
		n = 4
	}
	body := map[string]any{
		"instruction": instruction,
		"n":           n,
	}
	if ref := strings.TrimSpace(in.ReferenceText); ref != "" {
		// FishAudio 官方限制 reference_text 最多 150 字符；超出会被上游拒绝。
		if len([]rune(ref)) > 150 {
			ref = string([]rune(ref)[:150])
		}
		body["reference_text"] = ref
	}
	if lang := strings.TrimSpace(in.Language); lang != "" {
		body["language"] = lang
	}
	if in.Speed > 0 {
		body["speed"] = in.Speed
	}
	if in.Seed != nil {
		body["seed"] = *in.Seed
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	payload, err := c.doWithRetry(ctx, http.MethodPost, "/v1/voice-design", raw, "application/json",
		map[string]string{"model": "voice-design-1"})
	if err != nil {
		return nil, err
	}
	var out struct {
		Candidates []struct {
			ID          string `json:"id"`
			Index       int    `json:"index"`
			AudioBase64 string `json:"audio_base64"`
			SampleRate  int    `json:"sample_rate"`
			DurationMs  int    `json:"duration_ms"`
			Text        string `json:"text"`
			Language    string `json:"language"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, errors.New("FishAudio 音色设计返回了无法解析的内容")
	}
	if len(out.Candidates) == 0 {
		return nil, errors.New("FishAudio 没有返回设计候选，请换个描述后重试")
	}
	res := make([]FishVoiceDesignCandidate, 0, len(out.Candidates))
	for i, cand := range out.Candidates {
		if strings.TrimSpace(cand.AudioBase64) == "" {
			continue
		}
		pcm, err := base64.StdEncoding.DecodeString(cand.AudioBase64)
		if err != nil || len(pcm) < 2 {
			continue
		}
		sampleRate := cand.SampleRate
		if sampleRate <= 0 {
			sampleRate = 44100
		}
		var wav []byte
		// 兼容上游直接返回 WAV 的情况；当前官方返回裸 PCM。
		if len(pcm) >= 12 && string(pcm[0:4]) == "RIFF" && string(pcm[8:12]) == "WAVE" {
			wav = pcm
			sampleRate = WAVSampleRate(wav)
		} else {
			wav = PCM16WAV(pcm, sampleRate)
		}
		duration := cand.DurationMs
		if duration <= 0 {
			duration = WAVDurationMs(wav)
		}
		index := cand.Index
		if index <= 0 && i != 0 {
			index = i
		}
		res = append(res, FishVoiceDesignCandidate{
			ID: cand.ID, Index: index, Audio: wav, SampleRate: sampleRate,
			DurationMs: duration, Text: cand.Text, Language: cand.Language,
		})
	}
	if len(res) == 0 {
		return nil, errors.New("FishAudio 返回的设计音频为空，请重试")
	}
	return res, nil
}

// CreateVoice 用样本创建 FishAudio 持久克隆模型（fast 模式创建后立即可用）。
func (c *FishClient) CreateVoice(ctx context.Context, title string, sample []byte) (string, error) {
	if len(sample) == 0 {
		return "", errors.New("克隆样本为空")
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "ClearFrame Voice"
	}
	if len([]rune(title)) > 60 {
		title = string([]rune(title)[:60])
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("type", "tts")
	_ = mw.WriteField("title", title)
	_ = mw.WriteField("train_mode", "fast")
	_ = mw.WriteField("visibility", "private")
	part, err := mw.CreateFormFile("voices", "sample.wav")
	if err != nil {
		return "", err
	}
	if _, err := part.Write(sample); err != nil {
		return "", err
	}
	_ = mw.Close()

	payload, err := c.do(ctx, http.MethodPost, "/model", &buf, mw.FormDataContentType(), nil)
	if err != nil {
		return "", err
	}
	var out struct {
		ID      string `json:"_id"`
		State   string `json:"state"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return "", errors.New("FishAudio 创建音色返回了无法解析的内容")
	}
	if out.ID == "" {
		if out.Message != "" {
			return "", fmt.Errorf("FishAudio 创建音色失败：%s", out.Message)
		}
		return "", errors.New("FishAudio 创建音色失败：未返回模型 ID")
	}
	if out.State == "failed" {
		return "", errors.New("FishAudio 音色训练失败，请换一段更干净的样本重试")
	}
	return out.ID, nil
}

// FishASRResult FishAudio 语音转写结果。
type FishASRResult struct {
	Text         string  `json:"text"`
	Duration     float64 `json:"duration"`
	Language     string  `json:"language"`
	LanguageCode string  `json:"language_code"`
}

var fishSpeakerTag = regexp.MustCompile(`(?i)<\|speaker:\d+\|>`)

// Transcribe 语音转文字。FishAudio 直接接收音频或视频文件（取第一条音轨），
// 单次最长 60 分钟，由调用方控制上下文超时。
func (c *FishClient) Transcribe(ctx context.Context, audio []byte, filename, contentType, language string) (FishASRResult, error) {
	if err := c.ensureKey(); err != nil {
		return FishASRResult{}, err
	}
	if len(audio) == 0 {
		return FishASRResult{}, errors.New("没有可转写的音频")
	}
	if strings.TrimSpace(filename) == "" {
		filename = "input.wav"
	}
	filename = filepathBase(filename)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	language = strings.ToLower(strings.TrimSpace(language))
	if language != "" && language != "auto" && language != "zh" && language != "en" &&
		language != "ja" && language != "ko" && language != "yue" {
		language = ""
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	// 只要整段文本：不返回词级时间戳、不做说话人分离、不带 [laughter] 等音频事件。
	_ = mw.WriteField("ignore_timestamps", "true")
	_ = mw.WriteField("tag_audio_events", "false")
	_ = mw.WriteField("diarize", "false")
	if language != "" && language != "auto" {
		_ = mw.WriteField("language", language)
	}
	part, err := mw.CreateFormFile("audio", filename)
	if err != nil {
		return FishASRResult{}, err
	}
	if _, err := part.Write(audio); err != nil {
		return FishASRResult{}, err
	}
	if err := mw.Close(); err != nil {
		return FishASRResult{}, err
	}

	payload, err := c.do(ctx, http.MethodPost, "/v1/asr", &buf, mw.FormDataContentType(),
		map[string]string{"model": "transcribe-1-pro"})
	if err != nil {
		return FishASRResult{}, err
	}
	var out FishASRResult
	if err := json.Unmarshal(payload, &out); err != nil {
		return FishASRResult{}, errors.New("FishAudio 转写返回了无法解析的内容")
	}
	out.Text = strings.TrimSpace(fishSpeakerTag.ReplaceAllString(out.Text, ""))
	if out.Text == "" {
		return out, errors.New("没有识别到可用的语音内容，请确认文件里有人声")
	}
	return out, nil
}

func filepathBase(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		p = p[i+1:]
	}
	p = strings.TrimSpace(p)
	if p == "" {
		p = "input.wav"
	}
	if len([]rune(p)) > 80 {
		p = string([]rune(p)[:80])
	}
	return p
}

// FishPublicVoice 公共音色库条目（后台挑选预置音色用）
type FishPublicVoice struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Languages   []string `json:"languages"`
	Tags        []string `json:"tags"`
	TaskCount   int      `json:"taskCount"`
	LikeCount   int      `json:"likeCount"`
	Author      string   `json:"author"`
}

// ListPublicVoices 拉取 FishAudio 公共音色库（默认按热度排序）。
func (c *FishClient) ListPublicVoices(ctx context.Context, q string, page int) ([]FishPublicVoice, error) {
	if page < 1 {
		page = 1
	}
	vals := url.Values{}
	vals.Set("page_size", "30")
	vals.Set("page_number", strconv.Itoa(page))
	vals.Set("sort_by", "score")
	vals.Set("licensed", "true")
	if q = strings.TrimSpace(q); q != "" {
		vals.Set("title", q)
	}
	payload, err := c.do(ctx, http.MethodGet, "/model?"+vals.Encode(), nil, "", nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Items []struct {
			ID          string   `json:"_id"`
			Title       string   `json:"title"`
			Description string   `json:"description"`
			Type        string   `json:"type"`
			State       string   `json:"state"`
			Languages   []string `json:"languages"`
			Tags        []string `json:"tags"`
			TaskCount   int      `json:"task_count"`
			LikeCount   int      `json:"like_count"`
			Author      struct {
				Nickname string `json:"nickname"`
			} `json:"author"`
		} `json:"items"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return nil, errors.New("FishAudio 音色列表返回了无法解析的内容")
	}
	res := make([]FishPublicVoice, 0, len(out.Items))
	for _, it := range out.Items {
		if it.Type != "" && it.Type != "tts" {
			continue
		}
		if it.State != "" && it.State != "trained" {
			continue
		}
		if it.ID == "" || it.Title == "" {
			continue
		}
		res = append(res, FishPublicVoice{
			ID: it.ID, Title: it.Title, Description: it.Description,
			Languages: it.Languages, Tags: it.Tags,
			TaskCount: it.TaskCount, LikeCount: it.LikeCount, Author: it.Author.Nickname,
		})
	}
	return res, nil
}

// FishModelInfo 单个 FishAudio 模型详情。
type FishModelInfo struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Languages   []string `json:"languages"`
	Tags        []string `json:"tags"`
}

// ModelInfo 查询单个模型的名称、介绍、标签和支持语言（后台手动添加音色时自动补全）。
func (c *FishClient) ModelInfo(ctx context.Context, id string) (FishModelInfo, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return FishModelInfo{}, errors.New("缺少音色 ID")
	}
	payload, err := c.do(ctx, http.MethodGet, "/model/"+url.PathEscape(id), nil, "", nil)
	if err != nil {
		return FishModelInfo{}, err
	}
	var out struct {
		ID          string   `json:"_id"`
		Title       string   `json:"title"`
		Description string   `json:"description"`
		Languages   []string `json:"languages"`
		Tags        []string `json:"tags"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return FishModelInfo{}, errors.New("FishAudio 音色详情返回了无法解析的内容")
	}
	if out.ID == "" {
		out.ID = id
	}
	return FishModelInfo{
		ID: out.ID, Title: out.Title, Description: out.Description,
		Languages: out.Languages, Tags: out.Tags,
	}, nil
}

// ModelLanguages 查询单个公共音色支持的语言代码（后台自动标注预置音色用）。
func (c *FishClient) ModelLanguages(ctx context.Context, id string) ([]string, error) {
	info, err := c.ModelInfo(ctx, id)
	if err != nil {
		return nil, err
	}
	return info.Languages, nil
}
