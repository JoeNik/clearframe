package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"jxivideo/internal/auth"
	"jxivideo/internal/store"
)

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	stats := s.st.Stats()
	logs, total, _ := s.st.ListLogs(12, 0)
	voices, _ := s.st.ListVoices("", 1000)
	renders, _ := s.st.ListRenders("", 1000)

	var voiceBytes, renderBytes int64
	for _, v := range voices {
		voiceBytes += v.Size
	}
	for _, x := range renders {
		renderBytes += x.Size
	}
	writeOK(w, map[string]any{
		"stats":       stats,
		"recentLogs":  logs,
		"logTotal":    total,
		"voices":      len(voices),
		"renders":     len(renders),
		"voiceBytes":  voiceBytes,
		"renderBytes": renderBytes,
		"users":       s.st.CountUsers(),
		"serverTime":  time.Now().Format("2006-01-02 15:04:05"),
	})
}

// ---------- 接口管理 ----------

func (s *Server) handleAdminInterfaces(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	list, total, err := s.st.ListInterfaces(status, r.URL.Query().Get("category"),
		r.URL.Query().Get("q"), queryInt(r, "limit", 500), queryInt(r, "offset", 0))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "读取失败")
		return
	}
	writeOK(w, map[string]any{"items": list, "total": total})
}

func (s *Server) handleAdminSaveInterface(w http.ResponseWriter, r *http.Request) {
	var it store.Interface
	if err := readJSON(r, &it); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求格式有误: "+err.Error())
		return
	}
	if strings.TrimSpace(it.Name) == "" || strings.TrimSpace(it.Slug) == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "接口名称与标识不能为空")
		return
	}
	it.ID = 0
	saved, err := s.st.SaveInterface(it)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "save_failed", "保存失败: "+err.Error())
		return
	}
	writeOK(w, map[string]any{"interface": saved})
}

func (s *Server) handleAdminUpdateInterface(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	cur, err := s.st.GetInterfaceByID(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "接口不存在")
		return
	}
	var it store.Interface
	if err := readJSON(r, &it); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求格式有误: "+err.Error())
		return
	}
	it.ID = cur.ID
	it.CreatedAt = cur.CreatedAt
	saved, err := s.st.SaveInterface(it)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "save_failed", "保存失败: "+err.Error())
		return
	}
	writeOK(w, map[string]any{"interface": saved})
}

func (s *Server) handleAdminPatchInterface(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	var body map[string]any
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求格式有误")
		return
	}
	if err := s.st.PatchInterface(id, body); err != nil {
		writeErr(w, http.StatusBadRequest, "patch_failed", "更新失败: "+err.Error())
		return
	}
	it, err := s.st.GetInterfaceByID(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "接口不存在")
		return
	}
	writeOK(w, map[string]any{"interface": it})
}

func (s *Server) handleAdminDeleteInterface(w http.ResponseWriter, r *http.Request) {
	if err := s.st.DeleteInterface(pathID(r)); err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "删除失败")
		return
	}
	writeOK(w, map[string]any{"ok": true})
}

// ---------- 分类 ----------

func (s *Server) handleAdminCategories(w http.ResponseWriter, r *http.Request) {
	cats, err := s.st.Categories()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "读取失败")
		return
	}
	stats := s.st.Stats()
	writeOK(w, map[string]any{"items": cats, "counts": stats.Categories})
}

func (s *Server) handleAdminSaveCategory(w http.ResponseWriter, r *http.Request) {
	var c store.Category
	if err := readJSON(r, &c); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求格式有误")
		return
	}
	saved, err := s.st.UpsertCategory(c)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "save_failed", "保存失败: "+err.Error())
		return
	}
	writeOK(w, map[string]any{"category": saved})
}

func (s *Server) handleAdminDeleteCategory(w http.ResponseWriter, r *http.Request) {
	if err := s.st.DeleteCategory(r.PathValue("slug")); err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "删除失败")
		return
	}
	writeOK(w, map[string]any{"ok": true})
}

// ---------- 设置 ----------

// maskSecret 只保留前后 4 位，避免 Cookie 等凭据明文回显到后台页面
func maskSecret(v string) string {
	r := []rune(v)
	if len(r) == 0 {
		return ""
	}
	if len(r) <= 12 {
		return "****"
	}
	return string(r[:4]) + "****" + string(r[len(r)-4:])
}

// istTokensMasked 多行 Token 逐行脱敏（每行一个 istero 账号的 token）
func istTokensMasked(v string) string {
	lines := strings.Split(v, "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, maskSecret(strings.TrimSpace(l)))
	}
	return strings.Join(out, "\n")
}

// maskKeyLines 多行 API Key 逐行脱敏，空行与重复行丢弃。
func maskKeyLines(v string) string {
	lines := splitKeyLines(v)
	for i := range lines {
		if !strings.Contains(lines[i], "****") {
			lines[i] = maskSecret(lines[i])
		}
	}
	// 不在此处去重：两个短 Key 都会显示成 ****，但它们是两条独立占位，
	// 保存时按顺序与旧 Key 配对；去重会导致静默少一个 Key。
	return strings.Join(lines, "\n")
}

// mergeKeyLines 保存多 Key 表单时与旧值合并：
// 明文行是新 Key；掩码行按前后缀匹配旧 Key 并保留真实值，
// 匹配不到说明该 Key 已被删除，直接丢弃。
func mergeKeyLines(newVal, oldVal string) string {
	trimmed := strings.TrimSpace(newVal)
	switch {
	case trimmed == "":
		return oldVal // 表单没动 Key，视为未修改
	case strings.EqualFold(trimmed, "clear"):
		return ""
	}
	newLines := splitKeyLines(newVal)
	oldLines := splitKeyLines(oldVal)
	used := make([]bool, len(oldLines))
	out := make([]string, 0, len(newLines))
	for _, line := range newLines {
		if !strings.Contains(line, "****") {
			out = append(out, line)
			continue
		}
		head, tail := maskParts(line)
		for i, old := range oldLines {
			if used[i] {
				continue
			}
			if head == "" && tail == "" {
				// 短 Key 只回显 ****，没有前后缀可按，按顺序保留一条旧值。
				out = append(out, old)
				used[i] = true
				break
			}
			if strings.HasPrefix(old, head) && strings.HasSuffix(old, tail) {
				out = append(out, old)
				used[i] = true
				break
			}
		}
	}
	return strings.Join(dedupKeyLines(out), "\n")
}

func splitKeyLines(v string) []string {
	raw := strings.Split(strings.ReplaceAll(v, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(raw))
	for _, line := range raw {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func dedupKeyLines(lines []string) []string {
	seen := make(map[string]bool, len(lines))
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		out = append(out, line)
	}
	return out
}

func maskParts(line string) (head, tail string) {
	idx := strings.Index(line, "****")
	if idx < 0 {
		return "", ""
	}
	return line[:idx], line[idx+4:]
}

func maskedSettings(c store.Settings) store.Settings {
	c.XhsCookie = maskSecret(c.XhsCookie)
	c.IstTokens = istTokensMasked(c.IstTokens)
	c.IstToken = maskSecret(c.IstToken)
	c.UpstreamKey = maskSecret(c.UpstreamKey)
	c.DouyinSidecarKey = maskSecret(c.DouyinSidecarKey)
	c.SMTPPass = maskSecret(c.SMTPPass)
	c.TTS.APIKey = maskKeyLines(c.TTS.APIKey)
	c.TTS.Fish.APIKey = maskKeyLines(c.TTS.Fish.APIKey)
	// Providers 是切片：值拷贝只复制了 header，直接改元素会污染 Store 内存里的真实
	// 密钥，之后任何一次保存都会把掩码写进数据库。这里先复制一份再脱敏。
	if len(c.TTS.Enhance.Providers) > 0 {
		providers := make([]store.TTSAIProvider, len(c.TTS.Enhance.Providers))
		copy(providers, c.TTS.Enhance.Providers)
		for i := range providers {
			providers[i].APIKey = maskSecret(providers[i].APIKey)
		}
		c.TTS.Enhance.Providers = providers
	}
	return c
}

// preserveSecrets 保存时统一兜底：所有凭据字段若提交的是空值或脱敏值（含 "****"），
// 一律保留旧值，只有明确填了新值或 "clear" 才生效。
// 背景：后台多个保存路径（设置页、TTS 页、Token 探测按钮）都会整对象回写 settings，
// 任一页面的表单快照里带着脱敏值/旧空值，没有这层保护就会把真实密钥覆盖掉。
func preserveSecrets(cfg *store.Settings, old store.Settings) {
	keepStrict := func(newVal *string, oldVal string) {
		v := strings.TrimSpace(*newVal)
		switch {
		case strings.EqualFold(v, "clear"):
			*newVal = ""
		case v == "" || strings.Contains(v, "****"):
			*newVal = oldVal
		default:
			*newVal = v
		}
	}
	keepStrict(&cfg.XhsCookie, old.XhsCookie)
	keepStrict(&cfg.IstTokens, old.IstTokens)
	keepStrict(&cfg.IstToken, old.IstToken)
	keepStrict(&cfg.UpstreamKey, old.UpstreamKey)
	keepStrict(&cfg.DouyinSidecarKey, old.DouyinSidecarKey)
	keepStrict(&cfg.SMTPPass, old.SMTPPass)
	cfg.TTS.APIKey = mergeKeyLines(cfg.TTS.APIKey, old.TTS.APIKey)
	keepStrict(&cfg.PlaygroundKey, old.PlaygroundKey)
	// AI 标签增强供应商密钥：按 ID 对位保留
	oldProv := map[string]string{}
	for _, p := range old.TTS.Enhance.Providers {
		oldProv[p.ID] = p.APIKey
	}
	for i := range cfg.TTS.Enhance.Providers {
		p := &cfg.TTS.Enhance.Providers[i]
		if v := strings.TrimSpace(p.APIKey); v == "" || strings.Contains(v, "****") {
			if o, ok := oldProv[p.ID]; ok {
				p.APIKey = o
			}
		}
	}
	// FishAudio：支持多 Key（每行一个），掩码行按位置/前后缀保留真实值。
	cfg.TTS.Fish.APIKey = mergeKeyLines(cfg.TTS.Fish.APIKey, old.TTS.Fish.APIKey)
}

func (s *Server) handleAdminGetSettings(w http.ResponseWriter, r *http.Request) {
	writeOK(w, map[string]any{
		"settings":    maskedSettings(s.st.Settings()),
		"isteroQuota": s.istUpstreamInfo(),
	})
}

func (s *Server) handleAdminSaveSettings(w http.ResponseWriter, r *http.Request) {
	// 以当前配置为底再覆盖表单字段：后台页面只提交自己展示的字段，
	// 若不合并会把定时同步状态、每日额度等未展示配置清空。
	// 先深拷贝：readJSON 解码时会复用切片的底层数组，直接解码到 Settings()
	// 的返回值会改写 Store 内存里的供应商 Key；old 也会跟着被覆盖，导致
	// preserveSecrets 把表单里的脱敏值当成旧值写进数据库。
	cfg := s.st.Settings().Clone()
	old := cfg.Clone()
	if err := readJSON(r, &cfg); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求格式有误: "+err.Error())
		return
	}
	// 所有凭据字段统一保护：提交空值/脱敏值视为未修改，填 clear 表示清空
	preserveSecrets(&cfg, old)
	if strings.TrimSpace(cfg.SiteName) == "" {
		cfg.SiteName = "清影 ClearFrame"
	}
	if cfg.RateLimitPerMin <= 0 {
		cfg.RateLimitPerMin = 120
	}
	if cfg.RateLimitBurst <= 0 {
		cfg.RateLimitBurst = 40
	}
	if cfg.MaxBodyMB <= 0 {
		cfg.MaxBodyMB = 4
	}
	if cfg.MaxBodyMB > 64 {
		cfg.MaxBodyMB = 64
	}
	if cfg.SessionTTLHours <= 0 {
		cfg.SessionTTLHours = 720
	}
	if cfg.SessionTTLHours > 24*365 {
		cfg.SessionTTLHours = 24 * 365
	}
	if cfg.LogKeepDay < 0 {
		cfg.LogKeepDay = 0
	}
	if cfg.LogKeepDay > 3650 {
		cfg.LogKeepDay = 3650
	}
	if cfg.UpstreamSyncIntervalMin < 15 {
		cfg.UpstreamSyncIntervalMin = 15
	}
	if cfg.UpstreamSyncIntervalMin > 7*24*60 {
		cfg.UpstreamSyncIntervalMin = 7 * 24 * 60
	}
	if cfg.SMTPPort <= 0 {
		cfg.SMTPPort = 465
	}
	if cfg.SMTPTLS == "" {
		cfg.SMTPTLS = "ssl"
	}
	if cfg.TTS.MaxUploadMB <= 0 {
		cfg.TTS.MaxUploadMB = 2
	}
	if cfg.TTS.MaxUploadMB > 10 {
		cfg.TTS.MaxUploadMB = 10
	}
	if cfg.TTS.MaxVideoMB <= 0 {
		cfg.TTS.MaxVideoMB = 50
	}
	if cfg.TTS.MaxVideoMB > 500 {
		cfg.TTS.MaxVideoMB = 500
	}
	if cfg.TTS.MaxChars <= 0 {
		cfg.TTS.MaxChars = 2000
	}
	if cfg.TTS.TimeoutSec <= 0 {
		cfg.TTS.TimeoutSec = 90
	}
	if cfg.TTS.KeepRenderDay < 0 {
		cfg.TTS.KeepRenderDay = 0
	}
	if cfg.TTS.KeepRenderDay > 3650 {
		cfg.TTS.KeepRenderDay = 3650
	}
	if cfg.TTS.VoiceKeepDay < 0 {
		cfg.TTS.VoiceKeepDay = 0
	}
	if cfg.TTS.VoiceKeepDay > 3650 {
		cfg.TTS.VoiceKeepDay = 3650
	}
	if cfg.TTS.Provider != "fish" {
		cfg.TTS.Provider = "mimo"
	}
	if cfg.TTS.BaseURL == "" {
		cfg.TTS.BaseURL = "https://api.xiaomimimo.com/v1"
	}
	if cfg.TTS.Model == "" {
		cfg.TTS.Model = "mimo-v2.5-tts-voiceclone"
	}
	// FishAudio：清洗模型列表与预置音色
	if cfg.TTS.Fish.BaseURL == "" {
		cfg.TTS.Fish.BaseURL = "https://api.fish.audio"
	}
	models := make([]string, 0, len(cfg.TTS.Fish.Models))
	seen := map[string]bool{}
	for _, m := range cfg.TTS.Fish.Models {
		m = strings.TrimSpace(m)
		if m == "" || seen[m] {
			continue
		}
		seen[m] = true
		models = append(models, m)
	}
	if len(models) == 0 {
		models = []string{"s3-pro", "s3-pro-free", "s2.1-pro", "s2-pro"}
	}
	cfg.TTS.Fish.Models = models
	if cfg.TTS.Fish.DefaultModel == "" || !seen[cfg.TTS.Fish.DefaultModel] {
		cfg.TTS.Fish.DefaultModel = models[0]
	}
	presets := make([]store.FishVoicePreset, 0, len(cfg.TTS.Fish.Presets))
	for _, p := range cfg.TTS.Fish.Presets {
		name := strings.TrimSpace(p.Name)
		if name == "" {
			continue
		}
		if len([]rune(name)) > 40 {
			name = string([]rune(name)[:40])
		}
		// 语言标签必须原样保留并按白名单清洗：早期重建时漏掉 Langs，
		// 导致后台每次保存都把预置音色的多语言标签清空。
		langs := make([]string, 0, len(p.Langs))
		seen := map[string]bool{}
		for _, l := range p.Langs {
			l = strings.TrimSpace(l)
			if _, ok := voiceLangWhitelist[l]; !ok || seen[l] {
				continue
			}
			seen[l] = true
			langs = append(langs, l)
		}
		desc := strings.TrimSpace(p.Desc)
		if len([]rune(desc)) > 240 {
			desc = string([]rune(desc)[:240])
		}
		presets = append(presets, store.FishVoicePreset{
			Name: name, RefID: strings.TrimSpace(p.RefID), Desc: desc,
			Hidden: p.Hidden, Langs: langs,
		})
		if len(presets) >= 100 {
			break
		}
	}
	cfg.TTS.Fish.Presets = presets
	// AI 情感标签增强：补齐默认协议/提示词并约束参数，再校验启用时的必填项。
	def := store.DefaultSettings()
	cfg.TTS.Enhance.Normalize(def.TTS.Enhance)
	if err := validateEnhanceConfig(cfg.TTS.Enhance); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_enhance", err.Error())
		return
	}
	if err := s.st.SaveSettings(cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "保存失败")
		return
	}
	writeOK(w, map[string]any{
		"settings":    maskedSettings(s.st.Settings()),
		"isteroQuota": s.istUpstreamInfo(),
	})
}

// ---------- 广告位 ----------

func (s *Server) handleAdminAds(w http.ResponseWriter, r *http.Request) {
	slots, err := s.st.AdSlots()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "读取失败")
		return
	}
	writeOK(w, map[string]any{"items": slots})
}

func (s *Server) handleAdminSaveAd(w http.ResponseWriter, r *http.Request) {
	var a store.AdSlot
	if err := readJSON(r, &a); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求格式有误")
		return
	}
	if a.Slot == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "广告位标识不能为空")
		return
	}
	if err := s.st.SaveAdSlot(a); err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "保存失败")
		return
	}
	writeOK(w, map[string]any{"ok": true})
}

// ---------- 用户 ----------

func (s *Server) handleAdminUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.st.ListUsers()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "读取失败")
		return
	}
	writeOK(w, map[string]any{"items": users})
}

type createUserReq struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     string `json:"role"`
	Note     string `json:"note"`
}

func (s *Server) handleAdminCreateUser(w http.ResponseWriter, r *http.Request) {
	var req createUserReq
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求格式有误")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if len(req.Username) < 3 {
		writeErr(w, http.StatusBadRequest, "bad_request", "用户名至少 3 位")
		return
	}
	if len(req.Password) < 8 {
		writeErr(w, http.StatusBadRequest, "weak_password", "密码至少 8 位")
		return
	}
	if req.Role != "admin" {
		req.Role = "user"
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "hash", "密码处理失败")
		return
	}
	u, err := s.st.CreateUser(req.Username, hash, req.Role, req.Note)
	if err != nil {
		writeErr(w, http.StatusConflict, "exists", "用户名已存在")
		return
	}
	writeOK(w, map[string]any{"user": u})
}

type updateUserReq struct {
	Password string `json:"password"`
	Role     string `json:"role"`
	Status   string `json:"status"`
	Note     string `json:"note"`
}

func (s *Server) handleAdminUpdateUser(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	var req updateUserReq
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求格式有误")
		return
	}
	hash := ""
	if req.Password != "" {
		if len(req.Password) < 8 {
			writeErr(w, http.StatusBadRequest, "weak_password", "密码至少 8 位")
			return
		}
		h, err := auth.HashPassword(req.Password)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "hash", "密码处理失败")
			return
		}
		hash = h
	}
	if req.Role != "" && req.Role != "admin" {
		req.Role = "user"
	}
	if err := s.st.UpdateUser(id, hash, req.Role, req.Status, req.Note); err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "保存失败")
		return
	}
	writeOK(w, map[string]any{"ok": true})
}

func (s *Server) handleAdminDeleteUser(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	me, _ := s.currentUser(r)
	if me.ID == id {
		writeErr(w, http.StatusBadRequest, "self", "不能删除当前登录账号")
		return
	}
	if err := s.st.DeleteUser(id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "删除失败")
		return
	}
	writeOK(w, map[string]any{"ok": true})
}

// ---------- 日志 ----------

func (s *Server) handleAdminLogs(w http.ResponseWriter, r *http.Request) {
	logs, total, err := s.st.ListLogs(queryInt(r, "limit", 100), queryInt(r, "offset", 0))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "读取失败")
		return
	}
	writeOK(w, map[string]any{"items": logs, "total": total})
}

// ---------- 导入导出 ----------

func (s *Server) handleAdminExport(w http.ResponseWriter, r *http.Request) {
	list, _, err := s.st.ListInterfaces("", "", "", 5000, 0)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "导出失败")
		return
	}
	cats, _ := s.st.Categories()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="interfaces-`+
		time.Now().Format("20060102-1504")+`.json"`)
	writeJSON(w, http.StatusOK, map[string]any{
		"version":    1,
		"exportedAt": time.Now().Format(time.RFC3339),
		"categories": cats,
		"interfaces": list,
	})
}

type importReq struct {
	Wipe       bool              `json:"wipe"`
	Interfaces []store.Interface `json:"interfaces"`
	Categories []store.Category  `json:"categories"`
}

func (s *Server) handleAdminImport(w http.ResponseWriter, r *http.Request) {
	var req importReq
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "JSON 解析失败: "+err.Error())
		return
	}
	if len(req.Interfaces) == 0 && len(req.Categories) == 0 {
		writeErr(w, http.StatusBadRequest, "empty", "没有可导入的数据")
		return
	}
	for _, c := range req.Categories {
		if _, err := s.st.UpsertCategory(c); err != nil {
			writeErr(w, http.StatusBadRequest, "import_failed", "分类导入失败: "+err.Error())
			return
		}
	}
	n, err := s.st.BulkReplaceInterfaces(req.Interfaces, req.Wipe)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "import_failed", "导入失败: "+err.Error())
		return
	}
	writeOK(w, map[string]any{"imported": n, "categories": len(req.Categories)})
}

// ---------- 音色（全量） ----------

func (s *Server) handleAdminVoices(w http.ResponseWriter, r *http.Request) {
	voices, err := s.st.ListVoices("", 2000)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "读取失败")
		return
	}
	renders, _ := s.st.ListRenders("", 500)
	writeOK(w, map[string]any{"voices": voices, "renders": renders,
		"total": len(voices), "voiceBytes": sumSize(voices)})
}

// handleAdminUpdateVoice 管理员更新公共克隆音色：发布状态与语言标签。
// 只有管理员路由会到达这里；发布前确认样本音频仍然存在。
func (s *Server) handleAdminUpdateVoice(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	v, err := s.st.GetVoice(id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "音色不存在")
		return
	}
	var body struct {
		Published *bool     `json:"published"`
		Langs     *[]string `json:"langs"`
	}
	if err := readJSON(r, &body); err != nil ||
		(body.Published == nil && body.Langs == nil) {
		writeErr(w, http.StatusBadRequest, "bad_request", "请提供 published 或 langs 字段")
		return
	}
	if body.Published != nil {
		if *body.Published && !v.HasAudio {
			writeErr(w, http.StatusBadRequest, "no_audio", "该音色没有可用样本，不能发布")
			return
		}
		if err := s.st.SetVoicePublished(v.ID, *body.Published); err != nil {
			writeErr(w, http.StatusInternalServerError, "db", "更新发布状态失败")
			return
		}
		v.Published = *body.Published
	}
	if body.Langs != nil {
		clean := []string{}
		seen := map[string]bool{}
		for _, l := range *body.Langs {
			if _, ok := voiceLangWhitelist[l]; !ok || seen[l] {
				continue
			}
			seen[l] = true
			clean = append(clean, l)
		}
		if err := s.st.SetVoiceLangs(v.ID, clean); err != nil {
			writeErr(w, http.StatusInternalServerError, "db", "更新语言标签失败")
			return
		}
		v.Langs = clean
	}
	writeOK(w, map[string]any{"voice": v})
}

func sumSize(vs []store.Voice) int64 {
	var n int64
	for _, v := range vs {
		n += v.Size
	}
	return n
}

var _ = strconv.Itoa
