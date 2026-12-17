package api

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"jxivideo/internal/store"
	"jxivideo/internal/tts"
)

// ttsEnhanceMeta 返回给前台的标签增强结果。原因码只用于界面提示，
// 不包含供应商错误详情；后台「测试」接口才返回可诊断的错误。
// Notes 附加转换备注：traditional 表示本次合成前做了简转繁。
type ttsEnhanceMeta struct {
	Attempted bool   `json:"attempted"`
	Applied   bool   `json:"applied"`
	Ms        int64  `json:"ms,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Notes     string `json:"notes,omitempty"`
}

func enhanceConfigured(e store.TTSEnhanceConfig) bool {
	p, ok := e.ActiveConfig()
	if !ok {
		return false
	}
	return strings.TrimSpace(p.BaseURL) != "" &&
		strings.TrimSpace(p.Model) != "" &&
		strings.TrimSpace(p.APIKey) != ""
}

func enhanceProviderEnabled(e store.TTSEnhanceConfig, provider string) bool {
	switch provider {
	case "fish":
		return e.FishEnabled
	case "mimo":
		return e.MimoEnabled
	default:
		return false
	}
}

func enhanceAvailable(e store.TTSEnhanceConfig, provider string) bool {
	return e.Enabled && enhanceConfigured(e) && enhanceProviderEnabled(e, provider)
}

func validateEnhanceURL(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("AI 接口地址无效，请填写完整的 http(s) 地址")
	}
	return nil
}

// validateEnhanceConfig 只在保存后台配置时使用。关闭状态下允许供应商留空，
// 打开时必须选中一个填写完整的供应商，避免静默失效。
func validateEnhanceConfig(e store.TTSEnhanceConfig) error {
	for _, p := range e.Providers {
		if err := validateEnhanceURL(p.BaseURL); err != nil {
			return fmt.Errorf("供应商「%s」：%w", p.Name, err)
		}
	}
	if !e.Enabled {
		return nil
	}
	if len(e.Providers) == 0 {
		return errors.New("启用 AI 标签增强前，请至少添加一个供应商")
	}
	p, ok := e.ActiveConfig()
	if !ok || strings.TrimSpace(e.ActiveProvider) == "" {
		return errors.New("请选择一个要启用的 AI 供应商")
	}
	if strings.TrimSpace(p.BaseURL) == "" {
		return errors.New("启用 AI 标签增强前，请填写当前供应商的接口地址")
	}
	if strings.TrimSpace(p.Model) == "" {
		return errors.New("启用 AI 标签增强前，请填写当前供应商的模型名称")
	}
	if strings.TrimSpace(p.APIKey) == "" {
		return errors.New("启用 AI 标签增强前，请填写当前供应商的 API Key；免鉴权网关可填任意占位值")
	}
	if !e.FishEnabled && !e.MimoEnabled {
		return errors.New("请至少为一个声音供应商开启标签增强")
	}
	return nil
}

// applyTTSEnhance 在调用 TTS 之前尝试标签增强。任何失败都保留原文，
// 不阻断合成；返回原因码给前台做轻量提示。tone 是这一句的额外语气要求：
// 非空时不再使用后台的创作提示词，而是让 AI 只把语气转换成对应模型支持的
// 标签，正文必须保持原样。
func (s *Server) applyTTSEnhance(r *http.Request, cfg store.TTSConfig, provider, mode, text, tone string, want bool) (string, ttsEnhanceMeta) {
	var meta ttsEnhanceMeta
	if !want {
		return text, meta
	}
	e := cfg.Enhance
	ai, ok := e.ActiveConfig()
	if !e.Enabled || !enhanceProviderEnabled(e, provider) || !ok ||
		strings.TrimSpace(ai.BaseURL) == "" || strings.TrimSpace(ai.Model) == "" ||
		strings.TrimSpace(ai.APIKey) == "" {
		return text, meta
	}
	if mode == tts.ModeDesign {
		meta.Reason = "unsupported"
		return text, meta
	}
	if e.RequireLogin {
		if _, logged := s.currentUser(r); !logged {
			meta.Reason = "login_required"
			return text, meta
		}
	}
	prompt := e.MimoPrompt
	if provider == "fish" {
		prompt = e.FishPrompt
	}
	tone = strings.TrimSpace(tone)
	toneOnly := tone != ""
	if toneOnly {
		// 填了语气时不再使用后台的创作提示词：AI 只把语气转换成模型支持的
		// 标签，正文必须原样保留，避免额外的改写、扩写或语气创作。
		prompt = tts.BuildToneTagPrompt(provider, tone)
	}
	timeout := time.Duration(ai.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	meta.Attempted = true
	start := time.Now()
	enh := tts.NewEnhancer(timeout)
	req := tts.EnhanceRequest{
		Format:       ai.Format,
		BaseURL:      ai.BaseURL,
		APIKey:       ai.APIKey,
		Model:        ai.Model,
		Provider:     provider,
		Prompt:       prompt,
		Text:         text,
		MaxTokens:    ai.MaxTokens,
		Temperature:  ai.Temperature,
		SkipTagCheck: toneOnly,
	}
	checkTone := func(s string) (string, bool) {
		if !tts.EnhancedTextKeepsOriginal(text, s) {
			return "text_changed", false
		}
		if !tts.HasPerformanceTag(s, provider) {
			return "no_tags", false
		}
		return "", true
	}
	out, err := enh.Rewrite(ctx, req)
	meta.Ms = time.Since(start).Milliseconds()
	if err == nil && toneOnly {
		if reason, ok := checkTone(out); !ok {
			meta.Reason = reason
			// 只给一次纠正机会；仍然改正文或没有标签就回退原文。
			req.Prompt = prompt + "\n\n上一次输出不合格：正文必须与原文逐字一致，并且必须包含至少一个标签。请只输出插入语气标签后的原文。"
			retryOut, retryErr := enh.Rewrite(ctx, req)
			if retryErr != nil {
				meta.Ms = time.Since(start).Milliseconds()
				return text, meta
			}
			if reason2, ok2 := checkTone(retryOut); !ok2 {
				meta.Ms = time.Since(start).Milliseconds()
				meta.Reason = reason2
				return text, meta
			}
			out = retryOut
			meta.Reason = ""
		}
	} else if err == nil && tts.EnhancedTextRepeats(text, out) {
		// 推理模型偶尔会把原文和改写结果一起输出，直接合成会连读两遍。
		// 明确提醒一次仍失败就回退原文，避免把重复文本写进缓存。
		meta.Reason = "duplicated"
		req.Prompt = prompt + "\n\n上一次输出把正文重复了。请只输出一遍完整正文，不要重复原文，也不要输出“原文”“输出”之类的说明。"
		if retryOut, retryErr := enh.Rewrite(ctx, req); retryErr == nil && !tts.EnhancedTextRepeats(text, retryOut) {
			out = retryOut
			err = nil
			meta.Reason = ""
		} else {
			meta.Ms = time.Since(start).Milliseconds()
			return text, meta
		}
	}
	meta.Ms = time.Since(start).Milliseconds()
	if err != nil {
		meta.Reason = "failed"
		return text, meta
	}
	if utf8.RuneCountInString(out) > cfg.MaxChars {
		meta.Reason = "too_long"
		return text, meta
	}
	meta.Applied = true
	return out, meta
}

// taiwaneseRewritePrompt 固定的台语口语改写提示词（来自实测有效的方案）。
const taiwaneseRewritePrompt = `把下面這段話改寫成台灣閩南語口語，保持繁體字。
意思、數字、地名、人名一個都不能改。
多用「佇、閣、佮、遮、嘛、真濟、保庇、出世」這些台語詞，
不要保留「這裡、誕生、始建於、絡繹不絕」這類普通話書面詞。
只輸出改寫後的文本，不要解釋。`

// applyTaiwaneseRewrite 用已配置的 AI 供应商把繁体文本进一步改写成台语口语。
// 任何失败都原样返回（调用方保留词典转换结果），不阻断合成。
func (s *Server) applyTaiwaneseRewrite(r *http.Request, cfg store.TTSConfig, text string) (string, ttsEnhanceMeta) {
	var meta ttsEnhanceMeta
	e := cfg.Enhance
	ai, ok := e.ActiveConfig()
	if !ok || strings.TrimSpace(ai.BaseURL) == "" ||
		strings.TrimSpace(ai.Model) == "" || strings.TrimSpace(ai.APIKey) == "" {
		return text, meta
	}
	timeout := time.Duration(ai.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	meta.Attempted = true
	start := time.Now()
	out, err := tts.NewEnhancer(timeout).Rewrite(ctx, tts.EnhanceRequest{
		Format:       ai.Format,
		BaseURL:      ai.BaseURL,
		APIKey:       ai.APIKey,
		Model:        ai.Model,
		Provider:     "fish",
		Prompt:       taiwaneseRewritePrompt,
		Text:         text,
		MaxTokens:    ai.MaxTokens,
		Temperature:  ai.Temperature,
		SkipTagCheck: true,
	})
	meta.Ms = time.Since(start).Milliseconds()
	if err != nil || strings.TrimSpace(out) == "" {
		meta.Reason = "failed"
		return text, meta
	}
	if utf8.RuneCountInString(out) > cfg.MaxChars {
		meta.Reason = "too_long"
		return text, meta
	}
	meta.Applied = true
	return out, meta
}

// ---------- 后台测试与模型列表 ----------

type enhanceProviderPayload struct {
	Provider store.TTSAIProvider `json:"provider"`
}

type enhanceTestRequest struct {
	Text     string              `json:"text"`
	Target   string              `json:"target"`
	Provider store.TTSAIProvider `json:"provider"`
	Prompt   string              `json:"prompt"`
}

// normalizePostedProvider 归一化后台表单里的单个供应商。
// hadID 表示表单是否带有已保存供应商的 ID，用来判断能否沿用旧 Key。
func normalizePostedProvider(p store.TTSAIProvider) (store.TTSAIProvider, bool) {
	hadID := strings.TrimSpace(p.ID) != ""
	tmp := store.TTSEnhanceConfig{Providers: []store.TTSAIProvider{p}}
	tmp.Normalize(store.DefaultSettings().TTS.Enhance)
	return tmp.Providers[0], hadID
}

func (s *Server) postedEnhanceProvider(p store.TTSAIProvider) store.TTSAIProvider {
	p, hadID := normalizePostedProvider(p)
	key := strings.TrimSpace(p.APIKey)
	// 设置页回显的是脱敏 Key（如 abcd****wxyz），不能拿它直接调上游；
	// 按未填写处理，沿用已保存的同 ID 供应商 Key。
	if (key == "" || strings.Contains(key, "****")) && hadID {
		if stored, ok := s.st.Settings().TTS.Enhance.ProviderByID(p.ID); ok {
			p.APIKey = stored.APIKey
		}
	}
	return p
}

func validatePostedProvider(p store.TTSAIProvider) error {
	if err := validatePostedConnection(p); err != nil {
		return err
	}
	if strings.TrimSpace(p.Model) == "" {
		return errors.New("请先填写模型名称")
	}
	return nil
}

// validatePostedConnection 只校验拉取模型列表所需的连接信息。
// 此时用户还没有选择模型，不能因为 Model 为空而拦住请求。
func validatePostedConnection(p store.TTSAIProvider) error {
	if strings.TrimSpace(p.BaseURL) == "" {
		return errors.New("请先填写接口地址")
	}
	if err := validateEnhanceURL(p.BaseURL); err != nil {
		return err
	}
	if strings.TrimSpace(p.APIKey) == "" {
		return errors.New("请先填写 API Key；免鉴权网关可填任意占位值")
	}
	if strings.Contains(p.APIKey, "****") {
		return errors.New("当前显示的是脱敏 API Key，请先保存供应商配置或重新输入 Key 再测试")
	}
	return nil
}

func (s *Server) handleAdminEnhanceDefaults(w http.ResponseWriter, r *http.Request) {
	writeOK(w, map[string]any{
		"fishPrompt": store.DefaultFishEnhancePrompt,
		"mimoPrompt": store.DefaultMimoEnhancePrompt,
	})
}

func (s *Server) handleAdminEnhanceTest(w http.ResponseWriter, r *http.Request) {
	var body enhanceTestRequest
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求格式有误")
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" {
		writeErr(w, http.StatusBadRequest, "empty_text", "请填写要测试的文本")
		return
	}
	if utf8.RuneCountInString(text) > 4000 {
		writeErr(w, http.StatusBadRequest, "too_long", "测试文本请控制在 4000 字以内")
		return
	}
	target := strings.ToLower(strings.TrimSpace(body.Target))
	if target != "fish" && target != "mimo" {
		writeErr(w, http.StatusBadRequest, "bad_provider", "请选择 FishAudio 或 MiMo")
		return
	}
	p := s.postedEnhanceProvider(body.Provider)
	if err := validatePostedProvider(p); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_provider", err.Error())
		return
	}
	prompt := strings.TrimSpace(body.Prompt)
	if prompt == "" {
		stored := s.st.Settings().TTS.Enhance
		if target == "fish" {
			prompt = stored.FishPrompt
		} else {
			prompt = stored.MimoPrompt
		}
	}
	if prompt == "" {
		writeErr(w, http.StatusBadRequest, "empty_prompt", "请先填写提示词")
		return
	}
	timeout := time.Duration(p.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	start := time.Now()
	out, err := tts.NewEnhancer(timeout).Rewrite(ctx, tts.EnhanceRequest{
		Format:      p.Format,
		BaseURL:     p.BaseURL,
		APIKey:      p.APIKey,
		Model:       p.Model,
		Provider:    target,
		Prompt:      prompt,
		Text:        text,
		MaxTokens:   p.MaxTokens,
		Temperature: p.Temperature,
	})
	if err != nil {
		writeErr(w, http.StatusBadGateway, "enhance_failed", err.Error())
		return
	}
	writeOK(w, map[string]any{
		"input":      text,
		"output":     out,
		"target":     target,
		"provider":   p.Name,
		"providerId": p.ID,
		"format":     p.Format,
		"model":      p.Model,
		"ms":         time.Since(start).Milliseconds(),
	})
}

type enhanceSynthRequest struct {
	Text   string `json:"text"`
	Target string `json:"target"`
	// RefID / VoiceName 用于后台试跑时指定 FishAudio 音色；RefID 为空表示默认音色。
	RefID     string `json:"refId,omitempty"`
	VoiceName string `json:"voiceName,omitempty"`
	// Voice 用于后台试跑时指定 MiMo 官方预置音色。
	Voice string `json:"voice,omitempty"`
}

// handleAdminEnhanceSynth 把测试得到的带标签文本交给对应 TTS 合成，
// 只返回音频（base64），不写入合成记录，用于后台试听完整效果。
func (s *Server) handleAdminEnhanceSynth(w http.ResponseWriter, r *http.Request) {
	var body enhanceSynthRequest
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求格式有误")
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" {
		writeErr(w, http.StatusBadRequest, "empty_text", "没有可合成的文本")
		return
	}
	cfg := s.st.Settings().TTS
	if utf8.RuneCountInString(text) > cfg.MaxChars {
		writeErr(w, http.StatusBadRequest, "too_long", fmt.Sprintf("文本超出 %d 字上限", cfg.MaxChars))
		return
	}
	target := strings.ToLower(strings.TrimSpace(body.Target))
	timeout := time.Duration(cfg.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	start := time.Now()
	var audio []byte
	var err error
	var voice, model string
	switch target {
	case "fish":
		if strings.TrimSpace(cfg.Fish.APIKey) == "" {
			writeErr(w, http.StatusServiceUnavailable, "not_configured", "尚未配置 FishAudio API Key")
			return
		}
		refID := strings.TrimSpace(body.RefID)
		if len([]rune(refID)) > 200 {
			writeErr(w, http.StatusBadRequest, "bad_request", "音色 ID 过长")
			return
		}
		name := strings.TrimSpace(body.VoiceName)
		if name == "" {
			name = "默认音色"
		}
		model = pickFishModel(cfg, "")
		voice = "FishAudio · " + name
		fc := s.fishClient(cfg)
		audio, err = fc.Synthesize(ctx, text, refID, model, 0)
		if err != nil {
			audio, model, err = fishRetryFreeModels(func(m string) ([]byte, error) {
				return fc.Synthesize(ctx, text, refID, m, 0)
			}, cfg, model, err)
		}
	case "mimo":
		client, _ := s.ttsClient()
		v := strings.TrimSpace(body.Voice)
		label := v
		if v != "" {
			// 只接受内置的官方预置音色，避免任意字符串传给上游
			valid := false
			for _, rv := range tts.ReferenceVoices() {
				if rv.Kind == tts.ModePreset && rv.Voice == v {
					valid = true
					label = rv.Name
					break
				}
			}
			if !valid {
				writeErr(w, http.StatusBadRequest, "bad_voice", "未知的 MiMo 预置音色")
				return
			}
		} else {
			v = cfg.DefaultVoice
			if strings.HasPrefix(v, "ref:") {
				if rv, ok := tts.FindReferenceVoice(strings.TrimPrefix(v, "ref:")); ok && rv.Kind != tts.ModeDesign {
					v = rv.Voice
					label = rv.Name
				} else {
					v = ""
				}
			}
			if label == "" {
				label = v
			}
		}
		model = mimoModelFor(cfg, tts.ModePreset)
		voice = "MiMo · 预置 · " + label
		audio, err = client.Synthesize(ctx, tts.SynthRequest{
			Mode: tts.ModePreset, Voice: v, Text: text, MaxChars: cfg.MaxChars,
		})
	default:
		writeErr(w, http.StatusBadRequest, "bad_provider", "请选择 FishAudio 或 MiMo")
		return
	}
	if err != nil {
		writeTTSUpstreamErr(w, err)
		return
	}
	mime := "audio/wav"
	if len(audio) > 3 && string(audio[:3]) == "ID3" || (len(audio) > 1 && audio[0] == 0xFF && audio[1]&0xE0 == 0xE0) {
		mime = "audio/mpeg"
	}
	writeOK(w, map[string]any{
		"audio":    "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(audio),
		"voice":    voice,
		"model":    model,
		"size":     len(audio),
		"duration": tts.WAVDurationMs(audio),
		"ms":       time.Since(start).Milliseconds(),
	})
}

func (s *Server) handleAdminEnhanceModels(w http.ResponseWriter, r *http.Request) {
	var body enhanceProviderPayload
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求格式有误")
		return
	}
	p := s.postedEnhanceProvider(body.Provider)
	if err := validatePostedConnection(p); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_provider", err.Error())
		return
	}
	timeout := time.Duration(p.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	models, err := tts.NewEnhancer(timeout).Models(ctx, tts.ModelListRequest{
		Format:  p.Format,
		BaseURL: p.BaseURL,
		APIKey:  p.APIKey,
	})
	if err != nil {
		writeErr(w, http.StatusBadGateway, "models_failed", err.Error())
		return
	}
	writeOK(w, map[string]any{
		"models": models,
		"count":  len(models),
	})
}
