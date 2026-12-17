package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"jxivideo/internal/store"
	"jxivideo/internal/tts"
)

// 合成复用：同一用户、同一组生成条件（文本、音色、模型、语速、
// AI 情感标签、台语化朗读及其配置）只生成一次。记录被删除或按
// KeepRenderDay 清理后自然查不到，下次请求会重新生成。
const synthCacheVersion = 1

type synthCacheConditions struct {
	Version       int     `json:"v"`
	Provider      string  `json:"provider"`
	BaseURL       string  `json:"baseUrl"`
	Mode          string  `json:"mode"`
	VoiceID       int64   `json:"voiceId,omitempty"`
	Preset        string  `json:"preset,omitempty"`
	Design        string  `json:"design,omitempty"`
	Model         string  `json:"model"`
	Text          string  `json:"text"`
	Style         string  `json:"style,omitempty"`
	Tone          string  `json:"tone,omitempty"`
	Format        string  `json:"format"`
	Speed         float64 `json:"speed,omitempty"`
	Traditional   bool    `json:"traditional,omitempty"`
	TraditionalFP string  `json:"traditionalFp,omitempty"`
	Enhance       bool    `json:"enhance,omitempty"`
	EnhanceFP     string  `json:"enhanceFp,omitempty"`
	SegmentIndex  int     `json:"segmentIndex,omitempty"`
	SegmentTotal  int     `json:"segmentTotal,omitempty"`
}

// enhanceCacheState 判断本次请求是否真的会使用 AI 情感标签，并给出
// 影响输出结果的配置指纹。API Key 不参与指纹：换 Key 不应让缓存失效。
func (s *Server) enhanceCacheState(r *http.Request, cfg store.TTSConfig, provider, mode, tone string,
	want bool) (bool, string) {
	if !want {
		return false, ""
	}
	e := cfg.Enhance
	ai, ok := e.ActiveConfig()
	if !e.Enabled || !enhanceProviderEnabled(e, provider) || !ok ||
		strings.TrimSpace(ai.BaseURL) == "" || strings.TrimSpace(ai.Model) == "" ||
		strings.TrimSpace(ai.APIKey) == "" {
		return false, ""
	}
	if mode == tts.ModeDesign {
		return false, ""
	}
	if e.RequireLogin {
		if _, logged := s.currentUser(r); !logged {
			return false, ""
		}
	}
	tone = strings.TrimSpace(tone)
	var fp string
	if tone != "" {
		// 填了语气时不使用后台创作提示词，改为固定的“只转换标签”提示词；
		// 语气本身已进入主缓存键，这里只记录提示词版本和 AI 配置。
		fp = hashCacheParts("enhance-tone", tts.ToneTagPromptVersion, provider,
			ai.ID, ai.Format, ai.BaseURL, ai.Model,
			fmt.Sprint(ai.MaxTokens), fmt.Sprint(ai.Temperature))
	} else {
		prompt := e.MimoPrompt
		if provider == "fish" {
			prompt = e.FishPrompt
		}
		// ID/Format/BaseURL/Model/Prompt/采样参数都会改变 AI 输出；Key 只影响可用性，不参与。
		fp = hashCacheParts("enhance", ai.ID, ai.Format, ai.BaseURL, ai.Model, prompt,
			fmt.Sprint(ai.MaxTokens), fmt.Sprint(ai.Temperature))
	}
	return true, fp
}

// taiwaneseCacheFP 台语化改写的配置指纹。词典转换是确定性的，
// 只有开启 AI 润色时才需要把供应商与模型算进去。
func taiwaneseCacheFP(cfg store.TTSConfig) string {
	if !cfg.Fish.TaiwaneseLLM {
		return "dictionary"
	}
	ai, ok := cfg.Enhance.ActiveConfig()
	if !ok || strings.TrimSpace(ai.BaseURL) == "" ||
		strings.TrimSpace(ai.Model) == "" || strings.TrimSpace(ai.APIKey) == "" {
		return "llm-unconfigured"
	}
	return hashCacheParts("taiwanese", ai.ID, ai.Format, ai.BaseURL, ai.Model,
		fmt.Sprint(ai.MaxTokens), fmt.Sprint(ai.Temperature))
}

// synthCacheKey 把会改变最终音频的条件压成稳定哈希。
func synthCacheKey(cfg store.TTSConfig, provider string, body synthBody,
	enhanceActive bool, enhanceFP, traditionalFP string) string {
	mode := strings.ToLower(strings.TrimSpace(body.Mode))
	if mode != tts.ModePreset && mode != tts.ModeDesign {
		mode = tts.ModeClone
	}
	preset := strings.TrimSpace(body.Preset)
	tone := strings.TrimSpace(body.Tone)
	if !enhanceActive {
		// AI 不生效时语气提示词不会改变音频，不必让它参与缓存身份。
		tone = ""
	}
	segIndex, segTotal := body.SegmentIndex, body.SegmentTotal
	if segTotal < 2 || segIndex < 1 || segIndex > segTotal {
		segIndex, segTotal = 0, 0
	}
	// 批量分段位置也作为缓存身份：同一句话换到另一段时，
	// 记录里的「分段(2/3)」标签不能沿用上一段的缓存。
	model := ""
	baseURL := ""
	style := strings.TrimSpace(body.Style)
	speed := body.Speed
	switch provider {
	case "fish":
		baseURL = strings.TrimRight(strings.TrimSpace(cfg.Fish.BaseURL), "/")
		model = pickFishModel(cfg, body.Model)
		style = "" // FishAudio 不使用 Style 字段
		if mode == tts.ModePreset {
			pv, ok := findFishPreset(cfg, preset)
			if !ok {
				pv, _ = findFishPreset(cfg, "fish:preset:0")
			}
			preset = strings.TrimSpace(pv.RefID) + "\x00" + strings.TrimSpace(pv.Name)
		}
		// 与 FishClient.Synthesize 的处理保持一致：0/1 都视为默认语速。
		if speed <= 0 || speed == 1 {
			speed = 1
		}
		if speed < 0.5 {
			speed = 0.5
		}
		if speed > 2 {
			speed = 2
		}
	default:
		baseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
		mode = synthEnhanceMode(provider, body)
		model = mimoModelFor(cfg, mode)
		speed = 0
		if mode == tts.ModePreset && preset == "" {
			preset = strings.TrimSpace(cfg.DefaultVoice)
		}
	}
	format := strings.ToLower(strings.TrimSpace(body.Format))
	if format != "mp3" {
		format = "wav"
	}
	cond := synthCacheConditions{
		Version:       synthCacheVersion,
		Provider:      provider,
		BaseURL:       baseURL,
		Mode:          mode,
		VoiceID:       body.VoiceID,
		Preset:        preset,
		Design:        strings.TrimSpace(body.Design),
		Model:         model,
		Text:          strings.TrimSpace(body.Text),
		Style:         style,
		Tone:          tone,
		Format:        format,
		Speed:         speed,
		Traditional:   body.Traditional,
		TraditionalFP: traditionalFP,
		Enhance:       enhanceActive,
		EnhanceFP:     enhanceFP,
		SegmentIndex:  segIndex,
		SegmentTotal:  segTotal,
	}
	raw, _ := json.Marshal(cond)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func hashCacheParts(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}

// renderCacheCutoff 返回可复用记录的创建时间下限；0 表示不按时间限制。
func renderCacheCutoff(days int) int64 {
	if days <= 0 {
		return 0
	}
	return time.Now().AddDate(0, 0, -days).Unix()
}

// writeCachedSynthesis 返回缓存命中的结果，响应结构与新生成保持一致。
func writeCachedSynthesis(w http.ResponseWriter, render store.Render, start time.Time) {
	meta := ttsEnhanceMeta{Attempted: render.Enhance, Applied: render.Enhance}
	resp := map[string]any{
		"render":   render,
		"url":      fmt.Sprintf("/api/tts/renders/%d/audio", render.ID),
		"ms":       time.Since(start).Milliseconds(),
		"size":     render.Size,
		"duration": render.DurationMs,
		"enhance":  meta,
		"cached":   true,
	}
	if render.Traditional {
		meta.Notes = "traditional" // 仅供前端回显台语化文本标记
		resp["enhance"] = meta
		resp["finalText"] = render.Text
	}
	writeOK(w, resp)
}
