package api

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"jxivideo/internal/store"
	"jxivideo/internal/tts"
)

func (s *Server) ttsClient() (*tts.Client, store.TTSConfig) {
	cfg := s.st.Settings().TTS
	c := tts.New(cfg.BaseURL, cfg.APIKey, cfg.Model, cfg.PresetModel, cfg.DesignModel,
		time.Duration(cfg.TimeoutSec)*time.Second)
	c.Rotator = s.mimoKeys
	return c, cfg
}

func (s *Server) fishClient(t store.TTSConfig) *tts.FishClient {
	fc := tts.NewFish(t.Fish.BaseURL, t.Fish.APIKey)
	fc.Rotator = s.fishKeys
	return fc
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
		if name == "" || p.Hidden {
			continue
		}
		desc := strings.TrimSpace(p.Desc)
		if desc == "" {
			desc = "FishAudio 预置音色"
		}
		out = append(out, tts.ReferenceVoice{
			Key:  fmt.Sprintf("fish:preset:%d", i+1),
			Kind: "fish", Name: name, RefID: strings.TrimSpace(p.RefID),
			Desc:     desc,
			Langs:    p.Langs,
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

// pickFishModel 只有后台配置过的模型才允许透传，避免任意请求头注入。
// 默认模型也必须落在可用列表里：旧配置可能残留已从列表删除的付费模型，
// 不能让它在用户只保留免费模型后仍被调用。
func pickFishModel(t store.TTSConfig, requested string) string {
	requested = strings.TrimSpace(requested)
	for _, m := range t.Fish.Models {
		if strings.TrimSpace(m) == requested && requested != "" {
			return requested
		}
	}
	def := strings.TrimSpace(t.Fish.DefaultModel)
	if def != "" {
		if len(t.Fish.Models) == 0 {
			return def
		}
		for _, m := range t.Fish.Models {
			if strings.TrimSpace(m) == def {
				return def
			}
		}
	}
	for _, m := range t.Fish.Models {
		if m = strings.TrimSpace(m); m != "" {
			return m
		}
	}
	return "s3-pro"
}

// fishFreeModelCandidates 返回额度不足时可按顺序尝试的免费模型。
// FishAudio 的付费模型在余额为零时返回 402，免费模型只需换 model 头即可
// 用同一个 reference_id 继续合成自定义音色。
func fishFreeModelCandidates(t store.TTSConfig) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(m string) {
		m = strings.TrimSpace(m)
		if m == "" || seen[m] || !strings.HasSuffix(strings.ToLower(m), "-free") {
			return
		}
		seen[m] = true
		out = append(out, m)
	}
	for _, m := range t.Fish.Models {
		add(m)
	}
	// 官方文档优先推荐 s3-pro-free；部分线路的 402 文案会推荐 s2.1-pro-free。
	add("s3-pro-free")
	add("s2.1-pro-free")
	return out
}

// fishRetryFreeModels 在首次调用因 402 失败后依次尝试免费模型。
// firstErr 是已经发生的错误，避免把同一个付费模型再请求一遍。
// 返回实际成功的音频与模型；全部失败时保留原始错误，方便上层给出准确报文。
func fishRetryFreeModels(do func(model string) ([]byte, error), t store.TTSConfig,
	used string, firstErr error) ([]byte, string, error) {
	var fe *tts.FishHTTPError
	if firstErr == nil || !errors.As(firstErr, &fe) ||
		fe.Status != http.StatusPaymentRequired ||
		strings.HasSuffix(strings.ToLower(used), "-free") {
		return nil, used, firstErr
	}
	for _, free := range fishFreeModelCandidates(t) {
		if free == used {
			continue
		}
		if audio, err := do(free); err == nil {
			log.Printf("[tts] FishAudio 余额不足，已改用免费模型 %s", free)
			return audio, free, nil
		}
	}
	return nil, used, firstErr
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
	// 支持的语言标签：前端勾选（zh / zh-TW / nan 等），只保留白名单内的值
	langs := parseVoiceLangs(r.FormValue("langs"))
	durationMs, _ := strconv.Atoi(r.FormValue("durationMs"))
	if durationMs <= 0 || sampleMime == "audio/wav" {
		durationMs = tts.WAVDurationMs(sample)
	}
	if durationMs <= 0 {
		durationMs = tts.EstimateDurationMs(sample, sampleMime)
	}

	v, err := s.st.CreateVoice(store.Voice{
		Name: name, Owner: owner, Mime: sampleMime, DurationMs: durationMs, Source: source,
		Langs: langs,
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

// voiceLangWhitelist 语言标签白名单。nan = 闽南语/台语。
// 覆盖 FishAudio 公共音色库会返回的常见语言，便于自动识别时直接落库。
var voiceLangWhitelist = map[string]string{
	"zh":    "中文",
	"zh-TW": "繁體",
	"nan":   "闽南语",
	"yue":   "粤语",
	"en":    "English",
	"ja":    "日本語",
	"ko":    "한국어",
	"ru":    "Русский",
	"es":    "Español",
	"fr":    "Français",
	"de":    "Deutsch",
	"it":    "Italiano",
	"pt":    "Português",
	"ar":    "العربية",
	"id":    "Indonesia",
	"th":    "ไทย",
	"vi":    "Tiếng Việt",
	"tr":    "Türkçe",
	"nl":    "Nederlands",
	"pl":    "Polski",
}

// voiceLangOrder 语言标签的固定展示顺序。
var voiceLangOrder = []string{
	"zh", "zh-TW", "nan", "yue", "en", "ja", "ko", "ru", "es", "fr",
	"de", "it", "pt", "ar", "id", "th", "vi", "tr", "nl", "pl",
}

// normalizeFishLang 把 FishAudio 返回的语言代码归一到站内白名单。
// 兼容 zh-CN/zh-Hans → zh、zh-Hant/zh-HK → zh-TW、jp → ja、kr → ko 等写法。
func normalizeFishLang(raw string) string {
	l := strings.ToLower(strings.TrimSpace(raw))
	l = strings.ReplaceAll(l, "_", "-")
	switch l {
	case "zh", "zh-cn", "zh-hans", "cmn", "chinese", "mandarin":
		return "zh"
	case "zh-tw", "zh-hant", "zh-hk", "zh-mo":
		return "zh-TW"
	case "nan", "zh-nan", "min-nan", "taiwanese":
		return "nan"
	case "yue", "zh-yue", "cantonese":
		return "yue"
	case "jp", "japanese":
		return "ja"
	case "kr", "korean":
		return "ko"
	case "en", "english":
		return "en"
	}
	switch {
	case strings.HasPrefix(l, "en-"):
		return "en"
	case strings.HasPrefix(l, "ja-"):
		return "ja"
	case strings.HasPrefix(l, "ko-"):
		return "ko"
	}
	if _, ok := voiceLangWhitelist[l]; ok {
		return l
	}
	return ""
}

// hokkienVoiceName 名称里明确写台語/閩南語的音色。FishAudio 官方 languages
// 对这类音色经常只标 zh，后台自动识别时补一个 nan 标签，前台才会启用繁体朗读。
func hokkienVoiceName(name string) bool {
	l := strings.ToLower(name)
	for _, h := range []string{"台語", "台语", "閩南語", "闽南语", "hokkien", "taiwanese"} {
		if strings.Contains(l, h) {
			return true
		}
	}
	return false
}

// hokkienTags 公共音色的标签里是否明确标注了台语/闽南语。
// 官方 languages 常把这类音色只标成 zh，标签才是可靠信号。
func hokkienTags(tags []string) bool {
	for _, t := range tags {
		if hokkienVoiceName(t) {
			return true
		}
	}
	return false
}

func containsLang(langs []string, lang string) bool {
	for _, l := range langs {
		if l == lang {
			return true
		}
	}
	return false
}

// parseVoiceLangs 解析逗号分隔的语言标签，只保留白名单内的值，去重。
func parseVoiceLangs(raw string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		// 大小写归一（zh-tw -> zh-TW）
		if part == "zh-tw" {
			part = "zh-TW"
		}
		if _, ok := voiceLangWhitelist[part]; ok && !seen[part] {
			seen[part] = true
			out = append(out, part)
		}
	}
	return out
}

// handleSetVoiceLangs 更新自己克隆音色的语言标签。
// 管理员发布的音色只能由管理端修改（PATCH /api/admin/voices/{id}）。
func (s *Server) handleSetVoiceLangs(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.requireTTS(w, r)
	if !ok {
		return
	}
	var body struct {
		Langs []string `json:"langs"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求格式有误")
		return
	}
	clean := []string{}
	seen := map[string]bool{}
	for _, l := range body.Langs {
		if _, ok := voiceLangWhitelist[l]; !ok || seen[l] {
			continue
		}
		seen[l] = true
		clean = append(clean, l)
	}
	v, err := s.st.GetVoice(pathID(r))
	if err != nil || v.Owner != owner || v.Published {
		writeErr(w, http.StatusNotFound, "not_found", "音色不存在或已由管理员发布，不能直接修改")
		return
	}
	if err := s.st.SetVoiceLangs(v.ID, clean); err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "保存语言标签失败")
		return
	}
	writeOK(w, map[string]any{"ok": true, "langs": clean})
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
	// Traditional 为 true 时，合成前把简体文本转成繁体。
	// 闽南语/台语音色对繁体文本发音更准，前台在支持 nan 的音色上展示此开关。
	Traditional bool `json:"traditional,omitempty"`
	// Speed 为 FishAudio 语速倍率（0.5–2.0），0 表示默认。MiMo 不支持数值语速。
	Speed float64 `json:"speed,omitempty"`
	// 前端可选择关闭本次 AI 标签增强；不传时按后台配置默认开启。
	Enhance *bool `json:"enhance,omitempty"`
	// Tone 是这一句的额外语气要求（批量模式逐句填写）。非空时强制调用 AI，
	// 但 AI 只负责把语气转换成模型支持的标签，不参与正文改写；同时参与缓存键。
	Tone string `json:"tone,omitempty"`
	// Force 为 true 时跳过缓存查询，强制重新调用上游生成；
	// 新结果仍写入同一缓存键，后续相同条件会复用这次的结果。
	Force bool `json:"force,omitempty"`
	// SegmentIndex / SegmentTotal 是批量模式下这一句在原文里的位置（1 起）。
	// 会写入记录并参与批量缓存键，避免同一句话换段后把「分段(2/3)」标签串掉。
	SegmentIndex int `json:"segmentIndex,omitempty"`
	SegmentTotal int `json:"segmentTotal,omitempty"`
}

// normalizeSegment 清洗批量分段位置。只有 1..total 且 total>=2 时才保留；
// 客户端漏传或传错时按单独生成处理，不影响音频本身。
func normalizeSegment(index, total int) (int, int) {
	if total < 2 || index < 1 || index > total {
		return 0, 0
	}
	return index, total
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

	tone := strings.TrimSpace(body.Tone)
	if len([]rune(tone)) > 200 {
		writeErr(w, http.StatusBadRequest, "tone_too_long", "语气提示词不能超过 200 字")
		return
	}
	body.SegmentIndex, body.SegmentTotal = normalizeSegment(body.SegmentIndex, body.SegmentTotal)
	wantEnhance := body.Enhance == nil || *body.Enhance || tone != ""
	enhanceActive, enhanceFP := s.enhanceCacheState(r, cfg, provider,
		synthEnhanceMode(provider, body), tone, wantEnhance)
	traditionalFP := ""
	if body.Traditional && provider == "fish" {
		traditionalFP = taiwaneseCacheFP(cfg)
	}
	cacheKey := synthCacheKey(cfg, provider, body, enhanceActive, enhanceFP, traditionalFP)
	start := time.Now()
	if !body.Force {
		if cached, ok := s.st.FindCachedRender(owner, cacheKey, renderCacheCutoff(cfg.KeepRenderDay)); ok {
			writeCachedSynthesis(w, cached, start)
			return
		}
	}
	enhancedText, enhanceMeta := s.applyTTSEnhance(r, cfg, provider, synthEnhanceMode(provider, body), body.Text, tone, wantEnhance)
	body.Text = enhancedText
	if !enhanceMeta.Applied && (enhanceActive || tone != "") {
		// AI 标签请求失败时，落库音频其实没有标签。不能把它挂在「已增强」的
		// 缓存键下，否则后续相同请求会一直复用无标签结果、不再重试 AI。
		// 语气提示词也一并移除：下一次带语气的请求必须重新尝试 AI。
		fallbackBody := body
		fallbackBody.Tone = ""
		cacheKey = synthCacheKey(cfg, provider, fallbackBody, false, "", traditionalFP)
	}
	if provider == "fish" {
		// 台语化只对 FishAudio 有意义：先 OpenCC 字形转台湾繁体，再用台语词典
		// 把普通话书面词换掉；后台开启 AI 台语改写时再让模型润色一遍。
		if body.Traditional {
			tw := tts.ToTaiwanese(tts.ToTraditionalChinese(body.Text))
			if cfg.Fish.TaiwaneseLLM {
				if out, meta := s.applyTaiwaneseRewrite(r, cfg, tw); meta.Applied {
					tw = out
				}
			}
			if tw != body.Text {
				body.Text = tw
				// 标记转换事实，前端在结果区回显台语化文本供核对
				enhanceMeta.Notes = "traditional"
			}
		}
		s.synthesizeFish(w, r, owner, cfg, body, start, enhanceMeta, cacheKey)
		return
	}
	s.synthesizeMimo(w, r, owner, cfg, body, start, enhanceMeta, cacheKey)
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
	cfg store.TTSConfig, body synthBody, start time.Time, enhanceMeta ttsEnhanceMeta, cacheKey string) {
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
		body.Text, req.Style, audio, start, enhanceMeta, cacheKey,
		body.SegmentIndex, body.SegmentTotal)
}

// synthesizeFish FishAudio 声音合成（预置音色 / 克隆音色）
func (s *Server) synthesizeFish(w http.ResponseWriter, r *http.Request, owner string,
	cfg store.TTSConfig, body synthBody, start time.Time, enhanceMeta ttsEnhanceMeta, cacheKey string) {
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
		refState := "待创建"
		if refID != "" {
			refState = "已存在 " + shortID(refID)
		}
		log.Printf("[tts] FishAudio 克隆合成 voice=%d(%q) model=%s fish_model=%s",
			v.ID, v.Name, model, refState)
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

	doSynth := func(m, ref string) ([]byte, error) {
		cctx, cancel := context.WithTimeout(r.Context(),
			time.Duration(cfg.TimeoutSec)*time.Second)
		defer cancel()
		return fc.Synthesize(cctx, body.Text, ref, m, body.Speed)
	}

	usedModel := model
	refBroken := false
	audio, err := doSynth(usedModel, refID)
	if err != nil && cloneVoice != nil && cloneVoice.FishModelID != "" {
		// 模型可能属于旧 API Key 账号或已被删除：重建一次后重试
		var fe *tts.FishHTTPError
		if errors.As(err, &fe) && fe.Status == http.StatusNotFound {
			log.Printf("[tts] FishAudio 克隆音色 %q 的模型 %s 已失效，尝试重建",
				cloneVoice.Name, shortID(refID))
			if id, e2 := s.createFishVoice(fc, cloneVoice.Name, normalized); e2 == nil {
				_ = s.st.SetVoiceFishModel(cloneVoice.ID, id)
				refID = id
				audio, err = doSynth(usedModel, refID)
				log.Printf("[tts] FishAudio 已重建克隆音色 %q（%s），用模型 %s 重试合成",
					cloneVoice.Name, shortID(id), usedModel)
			} else {
				// 重建失败（常见是新 Key 没有付费额度，/model 返回 402）不能吞掉：
				// 以重建错误为主错误，前端与日志才能看到真正原因。
				log.Printf("[tts] FishAudio 重建克隆音色 %q 失败: %v", cloneVoice.Name, e2)
				err = fmt.Errorf("音色在 FishAudio 的克隆模型已失效（%v）；重建失败：%w", err, e2)
				refBroken = true
			}
		}
	}
	if err != nil && !refBroken {
		// 付费模型余额不足时，FishAudio 会明确返回 402；免费模型支持同一个
		// reference_id，换 model 头即可继续用自定义音色，不必直接切到 MiMo。
		audio, usedModel, err = fishRetryFreeModels(func(m string) ([]byte, error) {
			return doSynth(m, refID)
		}, cfg, usedModel, err)
	}
	if err != nil {
		writeTTSUpstreamErr(w, err)
		return
	}
	s.finishSynthesis(w, owner, voiceID, voiceName, usedModel, body.Text, "", audio, start,
		enhanceMeta, cacheKey, body.SegmentIndex, body.SegmentTotal)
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

// shortID 日志里只保留上游 ID 前 8 位，够定位也不会刷屏。
func shortID(id string) string {
	if len(id) > 8 {
		return id[:8] + "…"
	}
	return id
}

func (s *Server) createFishVoice(fc *tts.FishClient, name string, sample []byte) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	id, err := fc.CreateVoice(ctx, name, sample)
	if err != nil {
		log.Printf("[tts] FishAudio 创建自定义音色失败 voice=%q: %v", name, err)
		return "", err
	}
	log.Printf("[tts] FishAudio 已创建自定义音色 voice=%q model=%s", name, shortID(id))
	return id, nil
}

func (s *Server) finishSynthesis(w http.ResponseWriter, owner string, voiceID int64,
	voiceName, model, text, style string, audio []byte, start time.Time,
	enhanceMeta ttsEnhanceMeta, cacheKey string, segmentIndex, segmentTotal int) {
	elapsed := time.Since(start).Milliseconds()
	render, err := s.st.CreateRender(store.Render{
		Owner: owner, VoiceID: voiceID, VoiceName: voiceName, Model: model,
		Text: text, Style: style, Format: "wav",
		DurationMs:   tts.WAVDurationMs(audio),
		CacheKey:     cacheKey,
		Enhance:      enhanceMeta.Applied,
		Traditional:  enhanceMeta.Notes == "traditional",
		SegmentIndex: segmentIndex,
		SegmentTotal: segmentTotal,
	}, audio)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "保存合成结果失败")
		return
	}
	s.st.IncrCounter("renders_total", 1)
	resp := map[string]any{
		"render":   render,
		"url":      "/api/tts/renders/" + strconv.FormatInt(render.ID, 10) + "/audio",
		"ms":       elapsed,
		"size":     len(audio),
		"duration": render.DurationMs,
		"enhance":  enhanceMeta,
		"cached":   false,
	}
	// 转繁体合成时回传最终文本，前台展示供核对
	if enhanceMeta.Notes == "traditional" {
		resp["finalText"] = text
	}
	writeOK(w, resp)
}

func writeTTSUpstreamErr(w http.ResponseWriter, err error) {
	msg := err.Error()
	code := http.StatusBadGateway
	kind := "upstream"
	if strings.Contains(msg, "尚未配置") {
		code, kind = http.StatusServiceUnavailable, "not_configured"
	}
	// 额度/参数问题不是网关故障，保留上游语义，避免用户只看到笼统的 502。
	var fe *tts.FishHTTPError
	if errors.As(err, &fe) {
		switch fe.Status {
		case http.StatusPaymentRequired:
			code, kind = http.StatusPaymentRequired, "quota"
		case http.StatusTooManyRequests:
			code, kind = http.StatusTooManyRequests, "rate_limited"
		case http.StatusUnprocessableEntity, http.StatusBadRequest:
			code, kind = fe.Status, "upstream_bad_request"
		}
	}
	// 上游失败此前只回给前端，日志里只有一行 502 状态码，线上无从排查。
	// 错误文本里不含密钥（FishHTTPError 只保留状态码与上游 message），可以原样落日志。
	log.Printf("[tts] 上游失败 %d %s: %v", code, kind, err)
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
	parts := make([]string, 0, 4)
	if r.SegmentIndex > 0 && r.SegmentTotal > 1 {
		parts = append(parts, fmt.Sprintf("分段%d-%d", r.SegmentIndex, r.SegmentTotal))
	}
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
		// 试听也要跟随页面选中的模型，否则用户选了免费模型，
		// 试听仍会按后台默认的付费模型调用并报 402。
		model := pickFishModel(cfg, r.URL.Query().Get("model"))
		audio, err := fc.Synthesize(ctx, v.Sentence, v.RefID, model, 0)
		if err != nil {
			audio, _, err = fishRetryFreeModels(func(m string) ([]byte, error) {
				return fc.Synthesize(ctx, v.Sentence, v.RefID, m, 0)
			}, cfg, model, err)
		}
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
	model := pickFishModel(cfg, r.URL.Query().Get("model"))
	audio, err := fc.Synthesize(ctx,
		"你好，这是一段 FishAudio 音色试听。听听这个声音是否适合你的内容。",
		refID, model, 0)
	if err != nil {
		audio, _, err = fishRetryFreeModels(func(m string) ([]byte, error) {
			return fc.Synthesize(ctx,
				"你好，这是一段 FishAudio 音色试听。听听这个声音是否适合你的内容。",
				refID, m, 0)
		}, cfg, model, err)
	}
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
	// 官方 languages 对台语/闽南语音色经常只标 zh：按名称补一个 nan，
	// 加入预置后前台才会出现「台语化朗读」开关。
	for i := range items {
		if (hokkienVoiceName(items[i].Title) || hokkienTags(items[i].Tags)) &&
			!containsLang(items[i].Languages, "nan") {
			items[i].Languages = append(append([]string{}, items[i].Languages...), "nan")
		}
	}
	writeOK(w, map[string]any{"items": items})
}

// handleAdminFishModel 查询单个 FishAudio 模型的名称、介绍与支持语言。
// 后台手动填写音色 ID 时自动补全，名称输入框留空即可直接用官网名称。
func (s *Server) handleAdminFishModel(w http.ResponseWriter, r *http.Request) {
	cfg := s.st.Settings().TTS
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "缺少音色 ID")
		return
	}
	if len([]rune(id)) > 200 {
		writeErr(w, http.StatusBadRequest, "bad_request", "音色 ID 过长")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	info, err := s.fishClient(cfg).ModelInfo(ctx, id)
	if err != nil {
		code := http.StatusBadGateway
		if strings.Contains(err.Error(), "尚未配置") {
			code = http.StatusBadRequest
		}
		writeErr(w, code, "upstream", err.Error())
		return
	}
	langs := make([]string, 0, len(info.Languages)+1)
	seen := map[string]bool{}
	for _, v := range info.Languages {
		if n := normalizeFishLang(v); n != "" && !seen[n] {
			seen[n] = true
			langs = append(langs, n)
		}
	}
	if (hokkienVoiceName(info.Title) || hokkienTags(info.Tags)) && !seen["nan"] {
		langs = append(langs, "nan")
	}
	writeOK(w, map[string]any{
		"id":          info.ID,
		"title":       info.Title,
		"description": info.Description,
		"langs":       langs,
	})
}

// handleAdminFishSyncLangs 同步 FishAudio 预置音色的官网信息（语言标签 + 介绍）。
// 默认只处理缺少语言标签的条目；force=true 时重新识别全部语言，并补齐空白的音色介绍。
// 识别失败或返回空语言时保留原值；已有显示名称不会被官网标题覆盖。
func (s *Server) handleAdminFishSyncLangs(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Force  bool     `json:"force"`
		RefIDs []string `json:"refIds"`
	}
	_ = readJSON(r, &body)

	cfg := s.st.Settings().TTS
	if !cfg.Fish.Enabled || strings.TrimSpace(cfg.Fish.APIKey) == "" {
		writeErr(w, http.StatusBadRequest, "fish", "FishAudio 未启用或未配置 Key")
		return
	}
	fc := s.fishClient(cfg)

	want := map[string]bool{}
	for _, id := range body.RefIDs {
		if id = strings.TrimSpace(id); id != "" {
			want[id] = true
		}
	}
	ids := make([]string, 0, len(cfg.Fish.Presets))
	seen := map[string]bool{}
	for _, p := range cfg.Fish.Presets {
		id := strings.TrimSpace(p.RefID)
		if id == "" || seen[id] {
			continue
		}
		if !body.Force && len(p.Langs) > 0 {
			continue
		}
		if len(want) > 0 && !want[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		writeOK(w, map[string]any{
			"items": map[string][]string{}, "descs": map[string]string{},
			"synced": 0, "failed": 0, "total": 0,
		})
		return
	}

	type result struct {
		id    string
		langs []string
		desc  string
		err   error
	}
	results := make([]result, len(ids))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	for i, id := range ids {
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			info, err := fc.ModelInfo(ctx, id)
			if err != nil {
				results[i] = result{id: id, err: err}
				return
			}
			langs := make([]string, 0, len(info.Languages)+1)
			got := map[string]bool{}
			for _, v := range info.Languages {
				if n := normalizeFishLang(v); n != "" && !got[n] {
					got[n] = true
					langs = append(langs, n)
				}
			}
			if (hokkienVoiceName(info.Title) || hokkienTags(info.Tags)) && !got["nan"] {
				langs = append(langs, "nan")
			}
			results[i] = result{id: id, langs: langs, desc: strings.TrimSpace(info.Description)}
		}(i, id)
	}
	wg.Wait()

	found := map[string][]string{}
	descs := map[string]string{}
	failed := 0
	for _, r := range results {
		if r.err != nil {
			failed++
			continue
		}
		if len(r.langs) > 0 {
			found[r.id] = r.langs
		}
		if r.desc != "" {
			descs[r.id] = r.desc
		}
	}
	synced := 0
	if len(found) > 0 || len(descs) > 0 {
		_ = s.st.UpdateSettings(func(c *store.Settings) {
			for i := range c.TTS.Fish.Presets {
				p := &c.TTS.Fish.Presets[i]
				id := strings.TrimSpace(p.RefID)
				changed := false
				if langs, ok := found[id]; ok {
					if hokkienVoiceName(p.Name) && !containsLang(langs, "nan") {
						langs = append(langs, "nan")
					}
					p.Langs = langs
					changed = true
				}
				// 介绍只在空白时补，不覆盖管理员改过的文字。
				if p.Desc == "" {
					if d := descs[id]; d != "" {
						p.Desc = d
						changed = true
					}
				}
				if changed {
					synced++
				}
			}
		})
	}
	writeOK(w, map[string]any{
		"items":  found,
		"descs":  descs,
		"synced": synced,
		"failed": failed,
		"total":  len(ids),
	})
}
