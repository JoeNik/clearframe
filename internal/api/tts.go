package api

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"jxivideo/internal/store"
	"jxivideo/internal/tts"
)

func (s *Server) ttsClient() (*tts.Client, store.TTSConfig) {
	cfg := s.st.Settings().TTS
	return tts.New(cfg.BaseURL, cfg.APIKey, cfg.Model, cfg.PresetModel, cfg.DesignModel,
		time.Duration(cfg.TimeoutSec)*time.Second), cfg
}

func (s *Server) fishClient(t store.TTSConfig) *tts.FishClient {
	return tts.NewFish(t.Fish.BaseURL, t.Fish.APIKey)
}

// defaultProvider 返回站点默认音色供应商
func defaultProvider(t store.TTSConfig) string {
	if strings.EqualFold(strings.TrimSpace(t.Provider), "fish") {
		return "fish"
	}
	return "mimo"
}

func providerEnabled(t store.TTSConfig, provider string) bool {
	if provider == "fish" {
		return t.Fish.Enabled
	}
	return t.MimoEnabled
}

// fishPresetVoices 返回 FishAudio 预置音色目录（默认音色 + 后台配置）
func fishPresetVoices(t store.TTSConfig) []tts.ReferenceVoice {
	out := []tts.ReferenceVoice{{
		Key: "fish:preset:0", Kind: "fish", Name: "默认音色",
		Desc:     "FishAudio 默认音色，开箱即用",
		Sentence: "你好，我是 FishAudio 的默认音色。一段文字，就能变成自然的声音。",
	}}
	for i, p := range t.Fish.Presets {
		name := strings.TrimSpace(p.Name)
		if name == "" {
			continue
		}
		out = append(out, tts.ReferenceVoice{
			Key:  fmt.Sprintf("fish:preset:%d", i+1),
			Kind: "fish", Name: name, RefID: strings.TrimSpace(p.RefID),
			Desc:     "FishAudio 预置音色",
			Sentence: "你好，我是「" + name + "」，来自 FishAudio 音色库。希望这个声音适合你的视频。",
		})
	}
	return out
}

func findFishPreset(t store.TTSConfig, key string) (tts.ReferenceVoice, bool) {
	for _, v := range fishPresetVoices(t) {
		if v.Key == key {
			return v, true
		}
	}
	return tts.ReferenceVoice{}, false
}

// fishDemoKey 试听缓存按参考音色 ID 而非列表序号存放，后台调整列表不会错放缓存
func fishDemoKey(refID string) string {
	if refID == "" {
		return "fish:default"
	}
	return "fish:" + refID
}

// pickFishModel 只有后台配置过的模型才允许透传，避免任意请求头注入
func pickFishModel(t store.TTSConfig, requested string) string {
	requested = strings.TrimSpace(requested)
	for _, m := range t.Fish.Models {
		if m == requested {
			return requested
		}
	}
	if m := strings.TrimSpace(t.Fish.DefaultModel); m != "" {
		return m
	}
	if len(t.Fish.Models) > 0 {
		return t.Fish.Models[0]
	}
	return "s3-pro"
}

// asrProvider 返回当前可用的语音转写通道。
// FishAudio 支持视频/长音频，优先；没有 Fish 时退回 MiMo（仅 wav/mp3，短音频）。
func asrProvider(t store.TTSConfig) string {
	if t.Fish.Enabled && strings.TrimSpace(t.Fish.APIKey) != "" {
		return "fish"
	}
	if t.MimoEnabled && strings.TrimSpace(t.APIKey) != "" {
		return "mimo"
	}
	return ""
}

func (s *Server) handleTTSConfig(w http.ResponseWriter, r *http.Request) {
	cfg := s.st.Settings()
	t := cfg.TTS
	_, logged := s.currentUser(r)
	writeOK(w, map[string]any{
		"enabled":      t.Enabled,
		"hasKey":       strings.TrimSpace(t.APIKey) != "",
		"provider":     defaultProvider(t),
		"maxUploadMb":  t.MaxUploadMB,
		"maxVideoMb":   t.MaxVideoMB,
		"maxChars":     t.MaxChars,
		"defaultVoice": t.DefaultVoice,
		"guestAllowed": t.GuestAllowed,
		"presets":      tts.PresetVoices,
		"styles":       tts.StylePresets,
		"asr": map[string]any{
			"provider":   asrProvider(t),
			"maxMb":      t.MaxVideoMB,
			"mimoMaxSec": 120,
		},
		"models": map[string]string{
			"clone":  t.Model,
			"preset": t.PresetModel,
			"design": t.DesignModel,
		},
		"enhance": map[string]any{
			"enabled":      t.Enhance.Enabled,
			"configured":   enhanceConfigured(t.Enhance),
			"requireLogin": t.Enhance.RequireLogin,
			"loggedIn":     logged,
			"providers": map[string]any{
				"mimo": map[string]any{"enabled": t.Enhance.MimoEnabled},
				"fish": map[string]any{"enabled": t.Enhance.FishEnabled},
			},
		},
		"providers": map[string]any{
			"mimo": map[string]any{
				"enabled": t.MimoEnabled,
				"hasKey":  strings.TrimSpace(t.APIKey) != "",
			},
			"fish": map[string]any{
				"enabled":      t.Fish.Enabled,
				"hasKey":       strings.TrimSpace(t.Fish.APIKey) != "",
				"models":       t.Fish.Models,
				"defaultModel": t.Fish.DefaultModel,
			},
		},
	})
}

// handleTTSTranscribe 上传音频/视频，提取口播文案。
// 只做转写，不创建合成记录，也不消耗合成次数。
func (s *Server) handleTTSTranscribe(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireTTS(w, r); !ok {
		return
	}
	cfg := s.st.Settings().TTS
	maxMB := cfg.MaxVideoMB
	if maxMB <= 0 {
		maxMB = 50
	}
	maxBytes := int64(maxMB) * 1024 * 1024
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+1<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		code, kind, msg := http.StatusBadRequest, "bad_form", "读取上传文件失败："+err.Error()
		if strings.Contains(err.Error(), "too large") {
			code, kind = http.StatusRequestEntityTooLarge, "too_large"
			msg = fmt.Sprintf("文件超过 %d MB，请换更短的片段", maxMB)
		}
		writeErr(w, code, kind, msg)
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "no_file", "请选择要转写的音频或视频")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "read_failed", "读取上传文件失败")
		return
	}
	if len(data) == 0 {
		writeErr(w, http.StatusBadRequest, "empty_file", "文件是空的")
		return
	}
	if int64(len(data)) > maxBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large",
			fmt.Sprintf("文件超过 %d MB，请换更短的片段", maxMB))
		return
	}

	provider := strings.ToLower(strings.TrimSpace(r.FormValue("provider")))
	if provider == "" {
		provider = asrProvider(cfg)
	}
	language := strings.TrimSpace(r.FormValue("language"))
	contentType := strings.TrimSpace(hdr.Header.Get("Content-Type"))
	if contentType == "" || contentType == "application/octet-stream" {
		contentType = http.DetectContentType(data)
	}

	switch provider {
	case "fish":
		if !cfg.Fish.Enabled || strings.TrimSpace(cfg.Fish.APIKey) == "" {
			writeErr(w, http.StatusServiceUnavailable, "not_configured",
				"尚未配置 FishAudio，无法转写音频；请前往管理端「音色工坊」开启并填写 Key")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
		defer cancel()
		res, err := s.fishClient(cfg).Transcribe(ctx, data, hdr.Filename, contentType, language)
		if err != nil {
			writeTTSUpstreamErr(w, err)
			return
		}
		writeOK(w, map[string]any{
			"text": res.Text, "duration": res.Duration, "language": res.LanguageCode,
			"provider": "fish",
		})
	case "mimo":
		if !cfg.MimoEnabled || strings.TrimSpace(cfg.APIKey) == "" {
			writeErr(w, http.StatusServiceUnavailable, "not_configured",
				"尚未配置 MiMo，无法转写音频；请前往管理端「音色工坊」开启并填写 Key")
			return
		}
		format := ""
		switch {
		case strings.Contains(contentType, "wav") || (len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE"):
			format = "wav"
		case strings.Contains(contentType, "mpeg") || strings.Contains(contentType, "mp3") ||
			(len(data) > 3 && data[0] == 0x49 && data[1] == 0x44 && data[2] == 0x33):
			format = "mp3"
		}
		if format == "" {
			writeErr(w, http.StatusBadRequest, "bad_media",
				"MiMo 转写只支持 WAV / MP3，请换音频文件，或在后台启用 FishAudio 后转写视频")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
		defer cancel()
		client, _ := s.ttsClient()
		text, err := client.Transcribe(ctx, data, format, language)
		if err != nil {
			writeTTSUpstreamErr(w, err)
			return
		}
		writeOK(w, map[string]any{"text": text, "provider": "mimo"})
	default:
		writeErr(w, http.StatusServiceUnavailable, "not_configured",
			"转写功能需要启用 FishAudio 或 MiMo，请先在管理端「音色工坊」配置")
	}
}

// requireTTS 校验音色工坊可用性，返回 owner 标识
func (s *Server) requireTTS(w http.ResponseWriter, r *http.Request) (string, bool) {
	cfg := s.st.Settings()
	if !cfg.TTS.Enabled {
		writeErr(w, http.StatusForbidden, "disabled", "音色工坊已被管理员关闭")
		return "", false
	}
	u, logged := s.currentUser(r)
	if logged && s.st.BlockedUser(u.ID, u.Username) {
		noteAction(r, "blocked_user")
		writeErr(w, http.StatusForbidden, "user_blocked", "该账号已被限制访问")
		return "", false
	}
	if !cfg.TTS.GuestAllowed && !logged {
		writeErr(w, http.StatusUnauthorized, "login_required", "音色工坊需要登录后使用")
		return "", false
	}
	return s.ownerKey(w, r), true
}

func (s *Server) handleListVoices(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.requireTTS(w, r)
	if !ok {
		return
	}
	list, err := s.st.ListAvailableVoices(owner, 300)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "读取音色失败")
		return
	}
	writeOK(w, map[string]any{"items": list})
}

// handleCreateVoice 上传或录音保存音色
func (s *Server) handleCreateVoice(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.requireTTS(w, r)
	if !ok {
		return
	}
	cfg := s.st.Settings().TTS
	maxAudio := int64(cfg.MaxUploadMB) << 20
	if maxAudio <= 0 {
		maxAudio = 2 << 20
	}
	maxVideo := int64(cfg.MaxVideoMB) << 20
	if maxVideo < maxAudio {
		maxVideo = maxAudio
	}
	maxSource := maxAudio
	if maxVideo > maxSource {
		maxSource = maxVideo
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxSource+(1<<20))
	if err := r.ParseMultipartForm(maxSource + (256 << 10)); err != nil {
		writeErr(w, http.StatusBadRequest, "too_large",
			fmt.Sprintf("文件超出限制（音频 %d MB / 视频 %d MB）", cfg.MaxUploadMB, cfg.MaxVideoMB))
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	file, hdr, err := r.FormFile("audio")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "no_file", "请选择要上传的音频或视频文件")
		return
	}
	defer file.Close()

	if hdr.Size > maxSource {
		writeErr(w, http.StatusBadRequest, "too_large",
			fmt.Sprintf("文件超出限制（音频 %d MB / 视频 %d MB）", cfg.MaxUploadMB, cfg.MaxVideoMB))
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, maxSource+1))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "read_failed", "读取文件失败")
		return
	}
	if int64(len(data)) > maxSource {
		writeErr(w, http.StatusBadRequest, "too_large",
			fmt.Sprintf("文件超出限制（音频 %d MB / 视频 %d MB）", cfg.MaxUploadMB, cfg.MaxVideoMB))
		return
	}
	if len(data) < 1024 {
		writeErr(w, http.StatusBadRequest, "too_short", "文件过短或已损坏，建议 10 秒以上的人声")
		return
	}

	mime := tts.DetectMime(data)
	if mime == "" {
		writeErr(w, http.StatusBadRequest, "bad_format",
			"无法识别该文件。支持 WAV / MP3 / M4A 等音频，以及 MP4 / MOV / WEBM / MKV 等视频")
		return
	}

	// 统一转成 24kHz 单声道 16-bit WAV：
	// 1) 修复「克隆成功但音色不对」——排除非常规 WAV 与伪装成 mp3 的 AAC/MP4；
	// 2) 视频自动抽取音轨；
	// 3) 去首尾静音、最长 30 秒，提高 MiMo / FishAudio 的相似度。
	nctx, cancel := context.WithTimeout(r.Context(), 150*time.Second)
	defer cancel()
	sample, sampleMime, err := tts.NormalizeSample(nctx, data, mime)
	if err != nil {
		code := http.StatusBadRequest
		kind := "bad_media"
		if errors.Is(err, tts.ErrFFmpegMissing) {
			code, kind = http.StatusServiceUnavailable, "ffmpeg_missing"
		}
		writeErr(w, code, kind, err.Error())
		return
	}
	if int64(len(sample)) > maxAudio {
		writeErr(w, http.StatusBadRequest, "too_large",
			fmt.Sprintf("转换后样本超出 %d MB，请上传更短的音频", cfg.MaxUploadMB))
		return
	}

	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		name = "音色 " + time.Now().Format("01-02 15:04")
	}
	if len([]rune(name)) > 40 {
		name = string([]rune(name)[:40])
	}
	source := r.FormValue("source")
	if source != "record" {
		source = "upload"
	}
	durationMs, _ := strconv.Atoi(r.FormValue("durationMs"))
	if durationMs <= 0 || sampleMime == "audio/wav" {
		durationMs = tts.WAVDurationMs(sample)
	}
	if durationMs <= 0 {
		durationMs = tts.EstimateDurationMs(sample, sampleMime)
	}

	v, err := s.st.CreateVoice(store.Voice{
		Name: name, Owner: owner, Mime: sampleMime, DurationMs: durationMs, Source: source,
	}, sample)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "保存音色失败")
		return
	}
	s.st.IncrCounter("voices_total", 1)
	writeOK(w, map[string]any{"voice": v})
}

func (s *Server) handleRenameVoice(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.requireTTS(w, r)
	if !ok {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &body); err != nil || strings.TrimSpace(body.Name) == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "名称不能为空")
		return
	}
	v, err := s.st.GetVoice(pathID(r))
	if err != nil || v.Owner != owner || v.Published {
		writeErr(w, http.StatusNotFound, "not_found", "音色不存在或已由管理员发布，不能直接重命名")
		return
	}
	if err := s.st.RenameVoice(v.ID, strings.TrimSpace(body.Name)); err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "重命名失败")
		return
	}
	writeOK(w, map[string]any{"ok": true})
}

func (s *Server) handleVoiceAudio(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.requireTTS(w, r)
	if !ok {
		return
	}
	id := pathID(r)
	v, err := s.st.GetVoice(id)
	if err != nil || (v.Owner != owner && !v.Published && !isAdminRequest(s, r)) {
		writeErr(w, http.StatusNotFound, "not_found", "音色不存在")
		return
	}
	data, mime, err := s.st.VoiceAudio(id)
	if err != nil || len(data) == 0 {
		writeErr(w, http.StatusNotFound, "not_found", "音频不存在")
		return
	}
	serveAudio(w, r, data, mime, safeFilename(v.Name)+extForMime(mime))
}

func (s *Server) handleDeleteVoices(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.requireTTS(w, r)
	if !ok {
		return
	}
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if err := readJSON(r, &body); err != nil || len(body.IDs) == 0 {
		writeErr(w, http.StatusBadRequest, "bad_request", "请选择要删除的音色")
		return
	}
	n, err := s.st.DeleteVoices(body.IDs, owner)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "删除失败")
		return
	}
	writeOK(w, map[string]any{"deleted": n})
}

func (s *Server) handleClearVoices(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.requireTTS(w, r)
	if !ok {
		return
	}
	list, err := s.st.ListVoices(owner, 5000)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "读取失败")
		return
	}
	ids := make([]int64, 0, len(list))
	for _, v := range list {
		ids = append(ids, v.ID)
	}
	n, _ := s.st.DeleteVoices(ids, owner)
	writeOK(w, map[string]any{"deleted": n})
}

// handleDownloadVoices 打包下载选中音色
func (s *Server) handleDownloadVoices(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.requireTTS(w, r)
	if !ok {
		return
	}
	ids := parseIDs(r.URL.Query().Get("ids"))
	if len(ids) == 0 {
		writeErr(w, http.StatusBadRequest, "bad_request", "请选择要下载的音色")
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition",
		`attachment; filename="voices-`+time.Now().Format("20060102-1504")+`.zip"`)
	zw := zip.NewWriter(w)
	defer zw.Close()

	used := map[string]int{}
	for _, id := range ids {
		v, err := s.st.GetVoice(id)
		if err != nil || v.Owner != owner {
			continue
		}
		data, mime, err := s.st.VoiceAudio(id)
		if err != nil || len(data) == 0 {
			continue
		}
		base := safeFilename(v.Name)
		if c := used[base]; c > 0 {
			used[base] = c + 1
			base = fmt.Sprintf("%s-%d", base, c+1)
		} else {
			used[base] = 1
		}
		f, err := zw.Create(base + extForMime(mime))
		if err != nil {
			return
		}
		_, _ = f.Write(data)
	}
}

type synthBody struct {
	Provider string `json:"provider"`
	Mode     string `json:"mode"`
	VoiceID  int64  `json:"voiceId"`
	Preset   string `json:"preset"`
	Design   string `json:"design"`
	Text     string `json:"text"`
	Style    string `json:"style"`
	Format   string `json:"format"`
	Model    string `json:"model"`
	// 前端可选择关闭本次 AI 标签增强；不传时按后台配置默认开启。
	Enhance *bool `json:"enhance,omitempty"`
}

// handleSynthesize 合成语音并落库（按 provider 分流 MiMo / FishAudio）
func (s *Server) handleSynthesize(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.requireTTS(w, r)
	if !ok {
		return
	}
	cfg := s.st.Settings().TTS

	var body synthBody
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求格式有误")
		return
	}
	body.Text = strings.TrimSpace(body.Text)
	if body.Text == "" {
		writeErr(w, http.StatusBadRequest, "empty_text", "请输入要合成的文本")
		return
	}
	if len([]rune(body.Text)) > cfg.MaxChars {
		writeErr(w, http.StatusBadRequest, "too_long",
			fmt.Sprintf("文本超出 %d 字上限", cfg.MaxChars))
		return
	}

	provider := strings.ToLower(strings.TrimSpace(body.Provider))
	if provider == "" {
		provider = defaultProvider(cfg)
	}
	if provider != "mimo" && provider != "fish" {
		provider = defaultProvider(cfg)
	}
	if !providerEnabled(cfg, provider) {
		label := "MiMo"
		if provider == "fish" {
			label = "FishAudio"
		}
		writeErr(w, http.StatusForbidden, "provider_disabled", label+" 音色服务已被管理员关闭")
		return
	}

	start := time.Now()
	wantEnhance := body.Enhance == nil || *body.Enhance
	enhancedText, enhanceMeta := s.applyTTSEnhance(r, cfg, provider, synthEnhanceMode(provider, body), body.Text, wantEnhance)
	body.Text = enhancedText
	if provider == "fish" {
		s.synthesizeFish(w, r, owner, cfg, body, start, enhanceMeta)
		return
	}
	s.synthesizeMimo(w, r, owner, cfg, body, start, enhanceMeta)
}

// synthEnhanceMode 在进入供应商实现前解析实际合成模式。
// MiMo 的 ref: 设计人设在 synthesizeMimo 内才切换成 design，这里提前识别，
// 避免给不支持音频标签的设计模型做无意义的 AI 标注。
func synthEnhanceMode(provider string, body synthBody) string {
	if provider != "mimo" {
		return body.Mode
	}
	switch body.Mode {
	case tts.ModePreset:
		if strings.HasPrefix(strings.TrimSpace(body.Preset), "ref:") {
			if v, ok := tts.FindReferenceVoice(strings.TrimPrefix(strings.TrimSpace(body.Preset), "ref:")); ok && v.Kind == "design" {
				return tts.ModeDesign
			}
		}
		return tts.ModePreset
	case tts.ModeDesign:
		return tts.ModeDesign
	default:
		return tts.ModeClone
	}
}

// synthesizeMimo MiMo 声音合成（预置 / 原创设计 / 克隆）
func (s *Server) synthesizeMimo(w http.ResponseWriter, r *http.Request, owner string,
	cfg store.TTSConfig, body synthBody, start time.Time, enhanceMeta ttsEnhanceMeta) {
	client, _ := s.ttsClient()
	req := tts.SynthRequest{
		Mode:     body.Mode,
		Text:     body.Text,
		Style:    strings.TrimSpace(body.Style),
		Format:   body.Format,
		MaxChars: 300,
	}

	ctx, cancel := context.WithTimeout(r.Context(),
		time.Duration(cfg.TimeoutSec)*time.Second)
	defer cancel()

	var voiceName string
	switch body.Mode {
	case tts.ModePreset:
		req.Mode = tts.ModePreset
		req.Voice = body.Preset
		if req.Voice == "" {
			req.Voice = cfg.DefaultVoice
		}
		// ref: 前缀 = 本站参考音色目录（官方预置或原创设计人设）。
		// 设计人设没有固定音色 ID，按目录里的描述转 design 模式生成。
		if strings.HasPrefix(req.Voice, "ref:") {
			if v, ok := tts.FindReferenceVoice(strings.TrimPrefix(req.Voice, "ref:")); ok {
				voiceName = "MiMo · 参考 · " + v.Name
				if v.Kind == "design" {
					req.Mode = tts.ModeDesign
					req.DesignHint = v.Hint
				} else {
					req.Voice = v.Voice
				}
				break
			}
		}
		voiceName = "MiMo · 预置 · " + req.Voice
	case tts.ModeDesign:
		req.Mode = tts.ModeDesign
		req.DesignHint = strings.TrimSpace(body.Design)
		if req.DesignHint == "" {
			writeErr(w, http.StatusBadRequest, "bad_request", "请填写音色设计描述")
			return
		}
		voiceName = "MiMo · 设计音色"
	default:
		if body.VoiceID <= 0 {
			writeErr(w, http.StatusBadRequest, "no_voice", "请先选择一个克隆音色")
			return
		}
		v, err := s.st.GetVoice(body.VoiceID)
		if err != nil || (v.Owner != owner && !v.Published && !isAdminRequest(s, r)) {
			writeErr(w, http.StatusNotFound, "not_found", "音色不存在")
			return
		}
		sample, mime, err := s.st.VoiceAudio(v.ID)
		if err != nil || len(sample) == 0 {
			writeErr(w, http.StatusNotFound, "not_found", "音色样本已丢失，请重新上传")
			return
		}
		// 老版本音频在合成时再做一次归一化；新上传的入库前已统一。
		norm, nmime, nerr := tts.NormalizeSample(ctx, sample, mime)
		if nerr != nil {
			writeErr(w, http.StatusBadRequest, "bad_sample",
				"音色样本不可用："+nerr.Error()+"。请重新上传一段清晰人声")
			return
		}
		req.Mode = tts.ModeClone
		req.VoiceClone = tts.DataURI(nmime, norm)
		req.VoiceID = v.ID
		voiceName = "MiMo · " + v.Name
	}

	audio, err := client.Synthesize(ctx, req)
	if err != nil {
		writeTTSUpstreamErr(w, err)
		return
	}
	s.finishSynthesis(w, owner, req.VoiceID, voiceName, mimoModelFor(cfg, req.Mode),
		body.Text, req.Style, audio, start, enhanceMeta)
}

// synthesizeFish FishAudio 声音合成（预置音色 / 克隆音色）
func (s *Server) synthesizeFish(w http.ResponseWriter, r *http.Request, owner string,
	cfg store.TTSConfig, body synthBody, start time.Time, enhanceMeta ttsEnhanceMeta) {
	if strings.TrimSpace(cfg.Fish.APIKey) == "" {
		writeErr(w, http.StatusServiceUnavailable, "not_configured",
			"尚未配置 FishAudio API Key，请前往管理端「音色工坊」设置")
		return
	}
	if body.Mode == tts.ModeDesign {
		writeErr(w, http.StatusBadRequest, "unsupported",
			"FishAudio 暂不支持文字设计音色，请选择预置音色或克隆音色")
		return
	}
	fc := s.fishClient(cfg)
	model := pickFishModel(cfg, body.Model)

	var refID, voiceName string
	var voiceID int64
	var cloneVoice *store.Voice
	var normalized []byte

	switch body.Mode {
	case tts.ModePreset:
		pv, ok := findFishPreset(cfg, strings.TrimSpace(body.Preset))
		if !ok {
			pv, _ = findFishPreset(cfg, "fish:preset:0")
		}
		refID = pv.RefID
		voiceName = "FishAudio · " + pv.Name
	default:
		if body.VoiceID <= 0 {
			writeErr(w, http.StatusBadRequest, "no_voice", "请先选择一个克隆音色")
			return
		}
		v, err := s.st.GetVoice(body.VoiceID)
		if err != nil || (v.Owner != owner && !v.Published && !isAdminRequest(s, r)) {
			writeErr(w, http.StatusNotFound, "not_found", "音色不存在")
			return
		}
		cloneVoice = &v
		voiceID = v.ID
		voiceName = "FishAudio · " + v.Name
		sample, sampleMime, err := s.st.VoiceAudio(v.ID)
		if err != nil || len(sample) == 0 {
			writeErr(w, http.StatusNotFound, "not_found", "音色样本已丢失，请重新上传")
			return
		}
		nctx, ncancel := context.WithTimeout(r.Context(), 150*time.Second)
		normalized, _, err = tts.NormalizeSample(nctx, sample, sampleMime)
		ncancel()
		if err != nil {
			writeErr(w, http.StatusBadRequest, "bad_sample",
				"音色样本不可用："+err.Error()+"。请重新上传一段清晰人声")
			return
		}
		refID = v.FishModelID
	}

	// 首次用 FishAudio 合成该克隆音色时，惰性创建持久克隆模型（fast 模式立即可用）
	if cloneVoice != nil && refID == "" {
		id, err := s.createFishVoice(fc, cloneVoice.Name, normalized)
		if err != nil {
			writeTTSUpstreamErr(w, err)
			return
		}
		_ = s.st.SetVoiceFishModel(cloneVoice.ID, id)
		refID = id
	}

	doSynth := func(ref string) ([]byte, error) {
		cctx, cancel := context.WithTimeout(r.Context(),
			time.Duration(cfg.TimeoutSec)*time.Second)
		defer cancel()
		return fc.Synthesize(cctx, body.Text, ref, model)
	}

	audio, err := doSynth(refID)
	if err != nil && cloneVoice != nil && cloneVoice.FishModelID != "" {
		// 模型可能属于旧 API Key 账号或已被删除：重建一次后重试
		var fe *tts.FishHTTPError
		if errors.As(err, &fe) && fe.Status == http.StatusNotFound {
			if id, e2 := s.createFishVoice(fc, cloneVoice.Name, normalized); e2 == nil {
				_ = s.st.SetVoiceFishModel(cloneVoice.ID, id)
				audio, err = doSynth(id)
			}
		}
	}
	if err != nil {
		writeTTSUpstreamErr(w, err)
		return
	}
	s.finishSynthesis(w, owner, voiceID, voiceName, model, body.Text, "", audio, start, enhanceMeta)
}

// mimoModelFor 返回本次 MiMo 合成实际使用的模型（与 tts.Client 的兜底保持一致）。
func mimoModelFor(t store.TTSConfig, mode string) string {
	switch mode {
	case tts.ModePreset:
		if m := strings.TrimSpace(t.PresetModel); m != "" {
			return m
		}
		return "mimo-v2.5-tts"
	case tts.ModeDesign:
		if m := strings.TrimSpace(t.DesignModel); m != "" {
			return m
		}
		return "mimo-v2.5-tts-voicedesign"
	default:
		if m := strings.TrimSpace(t.Model); m != "" {
			return m
		}
		return "mimo-v2.5-tts-voiceclone"
	}
}

func (s *Server) createFishVoice(fc *tts.FishClient, name string, sample []byte) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	return fc.CreateVoice(ctx, name, sample)
}

func (s *Server) finishSynthesis(w http.ResponseWriter, owner string, voiceID int64,
	voiceName, model, text, style string, audio []byte, start time.Time, enhanceMeta ttsEnhanceMeta) {
	elapsed := time.Since(start).Milliseconds()
	render, err := s.st.CreateRender(store.Render{
		Owner: owner, VoiceID: voiceID, VoiceName: voiceName, Model: model,
		Text: text, Style: style, Format: "wav",
		DurationMs: tts.WAVDurationMs(audio),
	}, audio)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "保存合成结果失败")
		return
	}
	s.st.IncrCounter("renders_total", 1)
	writeOK(w, map[string]any{
		"render":   render,
		"url":      "/api/tts/renders/" + strconv.FormatInt(render.ID, 10) + "/audio",
		"ms":       elapsed,
		"size":     len(audio),
		"duration": render.DurationMs,
		"enhance":  enhanceMeta,
	})
}

func writeTTSUpstreamErr(w http.ResponseWriter, err error) {
	msg := err.Error()
	code := http.StatusBadGateway
	kind := "upstream"
	if strings.Contains(msg, "尚未配置") {
		code, kind = http.StatusServiceUnavailable, "not_configured"
	}
	writeErr(w, code, kind, msg)
}

func (s *Server) handleListRenders(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.requireTTS(w, r)
	if !ok {
		return
	}
	list, err := s.st.ListRenders(owner, 100)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "读取失败")
		return
	}
	writeOK(w, map[string]any{"items": list})
}

func (s *Server) handleRenderAudio(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.requireTTS(w, r)
	if !ok {
		return
	}
	id := pathID(r)
	render, data, err := s.st.RenderByID(id)
	if err != nil || len(data) == 0 {
		writeErr(w, http.StatusNotFound, "not_found", "音频不存在")
		return
	}
	if !isAdminRequest(s, r) {
		list, _ := s.st.ListRenders(owner, 1000)
		found := false
		for _, x := range list {
			if x.ID == id {
				found = true
				break
			}
		}
		if !found {
			writeErr(w, http.StatusNotFound, "not_found", "音频不存在")
			return
		}
	}
	serveAudio(w, r, data, "audio/"+render.Format, renderBaseName(render)+".wav")
}

func (s *Server) handleDeleteRenders(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.requireTTS(w, r)
	if !ok {
		return
	}
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if err := readJSON(r, &body); err != nil || len(body.IDs) == 0 {
		writeErr(w, http.StatusBadRequest, "bad_request", "请选择要删除的记录")
		return
	}
	n, err := s.st.DeleteRenders(body.IDs, owner)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "删除失败")
		return
	}
	writeOK(w, map[string]any{"deleted": n})
}

func (s *Server) handleClearRenders(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.requireTTS(w, r)
	if !ok {
		return
	}
	list, _ := s.st.ListRenders(owner, 1000)
	ids := make([]int64, 0, len(list))
	for _, x := range list {
		ids = append(ids, x.ID)
	}
	n, _ := s.st.DeleteRenders(ids, owner)
	writeOK(w, map[string]any{"deleted": n})
}

func (s *Server) handleDownloadRenders(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.requireTTS(w, r)
	if !ok {
		return
	}
	ids := parseIDs(r.URL.Query().Get("ids"))
	if len(ids) == 0 {
		writeErr(w, http.StatusBadRequest, "bad_request", "请选择要下载的音频")
		return
	}
	mine := map[int64]bool{}
	if list, err := s.st.ListRenders(owner, 1000); err == nil {
		for _, x := range list {
			mine[x.ID] = true
		}
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition",
		`attachment; filename="tts-`+time.Now().Format("20060102-1504")+`.zip"`)
	zw := zip.NewWriter(w)
	defer zw.Close()

	for i, id := range ids {
		if !mine[id] && !isAdminRequest(s, r) {
			continue
		}
		render, data, err := s.st.RenderByID(id)
		if err != nil || len(data) == 0 {
			continue
		}
		f, err := zw.Create(fmt.Sprintf("%02d-%s.wav", i+1, renderBaseName(render)))
		if err != nil {
			return
		}
		_, _ = f.Write(data)
	}
}

// ---------- 工具 ----------

// renderBaseName 合成记录的可读名称：音色 + 模型 + 生成时间。
// 不把整段正文塞进文件名，避免合成记录与下载文件难以辨认。
func renderBaseName(r store.Render) string {
	parts := make([]string, 0, 3)
	if v := strings.TrimSpace(r.VoiceName); v != "" {
		parts = append(parts, v)
	}
	if m := strings.TrimSpace(r.Model); m != "" {
		parts = append(parts, m)
	}
	if len(parts) == 0 {
		return "tts-" + strconv.FormatInt(r.ID, 10)
	}
	if !r.CreatedAt.IsZero() {
		parts = append(parts, r.CreatedAt.Format("20060102-1504"))
	}
	return safeFilename(strings.Join(parts, " - "))
}

func parseIDs(s string) []int64 {
	var out []int64
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if n, err := strconv.ParseInt(part, 10, 64); err == nil && n > 0 {
			out = append(out, n)
		}
	}
	return out
}

func safeFilename(s string) string {
	s = strings.TrimSpace(s)
	bad := []string{"/", "\\", ":", "*", "?", `"`, "<", ">", "|", "\n", "\r", "\x00"}
	for _, b := range bad {
		s = strings.ReplaceAll(s, b, "-")
	}
	s = strings.Trim(s, ".- ")
	if s == "" {
		s = "audio"
	}
	if len([]rune(s)) > 60 {
		s = string([]rune(s)[:60])
	}
	return s
}

func extForMime(mime string) string {
	switch {
	case strings.Contains(mime, "mpeg"), strings.Contains(mime, "mp3"):
		return ".mp3"
	case strings.Contains(mime, "mp4"), strings.Contains(mime, "m4a"):
		return ".m4a"
	case strings.Contains(mime, "ogg"):
		return ".ogg"
	default:
		return ".wav"
	}
}

func serveAudio(w http.ResponseWriter, r *http.Request, data []byte, mime, filename string) {
	if mime == "" {
		mime = "audio/wav"
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Accept-Ranges", "none")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition",
			`attachment; filename="`+filename+`"; filename*=UTF-8''`+urlEncode(filename))
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func urlEncode(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			b.WriteString("%")
			const hex = "0123456789ABCDEF"
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0xF])
		}
	}
	return b.String()
}

var _ = json.Marshal
var _ = filepath.Base

// ---------- 参考音色 ----------

// handleRefVoices 参考音色目录（MiMo 预置/原创设计 + FishAudio 预置，含试听缓存状态）
func (s *Server) handleRefVoices(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireTTS(w, r); !ok {
		return
	}
	cfg := s.st.Settings().TTS
	mimo := tts.ReferenceVoices()
	for i := range mimo {
		mimo[i].Demo = s.st.HasVoiceDemo(mimo[i].Key)
	}
	fish := fishPresetVoices(cfg)
	for i := range fish {
		fish[i].Demo = s.st.HasVoiceDemo(fishDemoKey(fish[i].RefID))
	}
	writeOK(w, map[string]any{
		"mimo": map[string]any{"enabled": cfg.MimoEnabled, "items": mimo},
		"fish": map[string]any{"enabled": cfg.Fish.Enabled, "items": fish},
	})
}

// handleRefVoiceDemo 播放试听：命中缓存直接回，未命中现场合成并缓存
func (s *Server) handleRefVoiceDemo(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireTTS(w, r); !ok {
		return
	}
	cfg := s.st.Settings().TTS
	key := r.PathValue("key")

	// FishAudio 预置音色
	if strings.HasPrefix(key, "fish:") {
		if !cfg.Fish.Enabled {
			writeErr(w, http.StatusForbidden, "provider_disabled", "FishAudio 音色服务已被管理员关闭")
			return
		}
		v, found := findFishPreset(cfg, key)
		if !found {
			writeErr(w, http.StatusNotFound, "not_found", "参考音色不存在")
			return
		}
		cacheKey := fishDemoKey(v.RefID)
		if audio, mime, ok := s.st.GetVoiceDemo(cacheKey); ok {
			w.Header().Set("Content-Type", mime)
			w.Header().Set("Cache-Control", "private, max-age=86400")
			w.Write(audio)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 150*time.Second)
		defer cancel()
		fc := s.fishClient(cfg)
		audio, err := fc.Synthesize(ctx, v.Sentence, v.RefID, pickFishModel(cfg, ""))
		if err != nil {
			writeErr(w, http.StatusBadGateway, "synth", err.Error())
			return
		}
		mime := "audio/wav"
		s.st.SaveVoiceDemo(cacheKey, audio, mime)
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Cache-Control", "private, max-age=86400")
		w.Write(audio)
		return
	}

	// MiMo 参考音色
	if !cfg.MimoEnabled {
		writeErr(w, http.StatusForbidden, "provider_disabled", "MiMo 音色服务已被管理员关闭")
		return
	}
	v, found := tts.FindReferenceVoice(key)
	if !found {
		writeErr(w, http.StatusNotFound, "not_found", "参考音色不存在")
		return
	}
	if audio, mime, ok := s.st.GetVoiceDemo(key); ok {
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Cache-Control", "private, max-age=86400")
		w.Write(audio)
		return
	}
	client, _ := s.ttsClient()
	req := tts.SynthRequest{Text: v.Sentence, Format: "wav", MaxChars: 300}
	if v.Kind == "preset" {
		req.Mode = tts.ModePreset
		req.Voice = v.Voice
	} else {
		req.Mode = tts.ModeDesign
		req.DesignHint = v.Hint
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	audio, err := client.Synthesize(ctx, req)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "synth", err.Error())
		return
	}
	mime := "audio/wav"
	s.st.SaveVoiceDemo(key, audio, mime)
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Write(audio)
}

// handleAdminFishDemo 后台试听任意 FishAudio 参考音色。
// 支持尚未加入预置列表的公共音色，refId 为空时试听 FishAudio 默认音色。
// 结果按 refId 缓存，反复试听不会重复消耗上游额度。
func (s *Server) handleAdminFishDemo(w http.ResponseWriter, r *http.Request) {
	cfg := s.st.Settings().TTS
	refID := strings.TrimSpace(r.URL.Query().Get("refId"))
	if len([]rune(refID)) > 200 {
		writeErr(w, http.StatusBadRequest, "bad_request", "音色 ID 过长")
		return
	}
	cacheKey := fishDemoKey(refID)
	if audio, mime, ok := s.st.GetVoiceDemo(cacheKey); ok {
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Cache-Control", "private, max-age=86400")
		_, _ = w.Write(audio)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 150*time.Second)
	defer cancel()
	fc := s.fishClient(cfg)
	audio, err := fc.Synthesize(ctx,
		"你好，这是一段 FishAudio 音色试听。听听这个声音是否适合你的内容。",
		refID, pickFishModel(cfg, ""))
	if err != nil {
		code := http.StatusBadGateway
		if strings.Contains(err.Error(), "尚未配置") {
			code = http.StatusBadRequest
		}
		writeErr(w, code, "upstream", err.Error())
		return
	}
	s.st.SaveVoiceDemo(cacheKey, audio, "audio/wav")
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(audio)
}

// handleAdminFishVoices 拉取 FishAudio 公共音色库，供后台挑选预置音色
func (s *Server) handleAdminFishVoices(w http.ResponseWriter, r *http.Request) {
	cfg := s.st.Settings().TTS
	fc := s.fishClient(cfg)
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	items, err := fc.ListPublicVoices(ctx, r.URL.Query().Get("q"), queryInt(r, "page", 1))
	if err != nil {
		code := http.StatusBadGateway
		if strings.Contains(err.Error(), "尚未配置") {
			code = http.StatusBadRequest
		}
		writeErr(w, code, "upstream", err.Error())
		return
	}
	writeOK(w, map[string]any{"items": items})
}
