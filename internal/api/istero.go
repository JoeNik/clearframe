package api

// 起零数据（api.istero.com）上游接入。
// istero 的接口用注册后开发者中心下发的 Token 鉴权（Authorization: Bearer <token>，
// 未开启动态签名时无需 sign），返回 {code, message, data} 信封：
//
//	200 成功 / 202 余额不足 / 302 维护 / 400 参数错 / 403 Token 无效 / 429 QPS / 502 封禁
//
// 本站把它的能力包装成本地网关能力：统一 JSON 3.0 输出、统计每日额度消耗，
// 额度用尽当天直接拒绝并提示，避免上游计费/限流。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"jxivideo/internal/store"
)

const istBase = "https://api.istero.com"

// istero 状态码 → 本站语义
var istCodeText = map[int64]string{
	202: "起零数据今日额度已用完（余额不足），请明天再试或升级套餐",
	302: "起零数据接口维护中，稍后自动恢复",
	400: "起零数据拒绝了请求参数",
	403: "起零数据 Token 无效或已过期，请在后台检查",
	429: "起零数据 QPS 限制，稍等几秒再试",
	502: "起零数据账号被封禁/冻结，请登录平台查看",
}

// istTokenList 取全部已配置 Token（兼容旧单值字段 istToken），去空去重。
func (s *Server) istTokenList(cfg store.Settings) []string {
	seen := map[string]bool{}
	var out []string
	add := func(raw string) {
		for _, t := range strings.Split(raw, "\n") {
			t = strings.TrimSpace(t)
			if t != "" && !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	add(cfg.IstTokens)
	add(cfg.IstToken)
	return out
}

// istPickToken 按日+序号轮换选一个 Token：多账号时把每日额度摊到不同 token 上。
func (s *Server) istPickToken(cfg store.Settings, try int) string {
	toks := s.istTokenList(cfg)
	if len(toks) == 0 {
		return ""
	}
	base := int(time.Now().Unix()/86400) % len(toks)
	return toks[(base+try)%len(toks)]
}

// istQuota 返回（今日已用，每日上限）。counter 按 ISTERO|2006-01-02 计数，跨天自然清零。
func (s *Server) istQuota() (int64, int) {
	cfg := s.st.Settings()
	used := s.st.Counter("ISTERO|" + time.Now().Format("2006-01-02"))
	return used, cfg.IstDailyQuota
}

// istAvailable 检查 istero 是否配置且今日额度未用尽。返回错误时同时写好 gwError。
func (s *Server) istAvailable() (string, error) {
	cfg := s.st.Settings()
	if len(s.istTokenList(cfg)) == 0 {
		return "", errors.New("起零数据 Token 未配置，该能力依赖 api.istero.com，请联系管理员在后台「全局设置 → 起零数据」填写")
	}
	if used, quota := s.istQuota(); quota > 0 && used >= int64(quota) {
		return "", fmt.Errorf("起零数据今日免费额度（%d 次）已用完，该能力明天恢复", quota)
	}
	// 已记录的失败 token 不再用；第一个可用优先
	for try := 0; try < len(s.istTokenList(cfg)); try++ {
		tok := s.istPickToken(cfg, try)
		if !s.istTokenFailed(tok) {
			return tok, nil
		}
	}
	return "", errors.New("起零数据所有 Token 今日均不可用（额度耗尽或被限流），该能力明天恢复")
}

// istTokenFailed 记录/查询当日失败的 token（403/202/502 时标记，换下一个）
func (s *Server) istTokenFailed(tok string) bool {
	s.istTokMu.Lock()
	defer s.istTokMu.Unlock()
	key := time.Now().Format("2006-01-02") + "|" + tok
	_, bad := s.istBadTok[key]
	return bad
}

func (s *Server) istMarkTokenFailed(tok string) {
	s.istTokMu.Lock()
	defer s.istTokMu.Unlock()
	key := time.Now().Format("2006-01-02") + "|" + tok
	s.istBadTok[key] = true
	// 顺手清理过期条目
	day := time.Now().Format("2006-01-02")
	for k := range s.istBadTok {
		if !strings.HasPrefix(k, day+"|") {
			delete(s.istBadTok, k)
		}
	}
}

// istGet 调用 istero 接口；成功返回 data 原始 JSON，失败返回带语义的错误。
// 多 Token 时逐个尝试：鉴权/余额类失败标记该 token 并换下一个，QPS/网络类直接报错。
// 每次成功调用（code=200）计入当日额度。
func (s *Server) istGet(ctx context.Context, path, query string) (json.RawMessage, int, error) {
	target := istBase + path
	if query != "" {
		target += "?" + query
	}
	client := &http.Client{Transport: upstreamTransport, Timeout: 25 * time.Second}

	var lastStatus int
	var lastErr error
	cfg := s.st.Settings()
	toks := s.istTokenList(cfg)
	if len(toks) == 0 {
		return nil, http.StatusServiceUnavailable, errors.New("起零数据 Token 未配置，该能力依赖 api.istero.com，请联系管理员在后台「全局设置 → 起零数据」填写")
	}
	for try := 0; try < len(toks); try++ {
		token := s.istPickToken(cfg, try)
		if s.istTokenFailed(token) {
			continue
		}
		if used, quota := s.istQuota(); quota > 0 && used >= int64(quota) {
			return nil, http.StatusServiceUnavailable, fmt.Errorf("起零数据今日免费额度（%d 次）已用完，该能力明天恢复", quota)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, http.StatusBadRequest, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "ClearFrame-Gateway/1.0")
		resp, err := client.Do(req)
		if err != nil {
			return nil, http.StatusBadGateway, fmt.Errorf("请求起零数据失败：%w", err)
		}
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()
		if rerr != nil {
			return nil, http.StatusBadGateway, rerr
		}
		var env struct {
			Code    int64           `json:"code"`
			Message string          `json:"message"`
			Data    json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			return nil, http.StatusBadGateway, fmt.Errorf("起零数据返回了非 JSON 响应（HTTP %d）", resp.StatusCode)
		}
		if env.Code == 200 {
			s.st.IncrCounter("ISTERO|"+time.Now().Format("2006-01-02"), 1)
			return env.Data, http.StatusOK, nil
		}
		lastStatus = istHTTPStatus(env.Code)
		lastErr = istErrorText(env.Code, env.Message)
		switch env.Code {
		case 403, 202, 502:
			// token 级失败：标记换下一个
			s.istMarkTokenFailed(token)
			continue
		default:
			// 请求级失败（参数错/维护/QPS）：换 token 也没用，直接返回
			return nil, lastStatus, lastErr
		}
	}
	return nil, lastStatus, lastErr
}

func istHTTPStatus(code int64) int {
	switch code {
	case 202:
		return http.StatusServiceUnavailable
	case 429:
		return http.StatusTooManyRequests
	case 400:
		return http.StatusBadRequest
	case 403:
		return http.StatusForbidden
	case 302:
		return http.StatusServiceUnavailable
	}
	return http.StatusBadGateway
}

func istErrorText(code int64, msg string) error {
	if t := istCodeText[code]; t != "" {
		return errors.New(t)
	}
	if msg != "" {
		return errors.New("起零数据错误 " + strconv.FormatInt(code, 10) + "：" + msg)
	}
	return fmt.Errorf("起零数据返回未知状态码 %d", code)
}

// istUpstreamInfo 后台/前端展示用：来源与额度快照
func (s *Server) istUpstreamInfo() map[string]any {
	cfg := s.st.Settings()
	toks := s.istTokenList(cfg)
	used, quota := s.istQuota()
	// 单账号显示 1；多账号时额度应按账号数放大（管理员自己掌握每个号的上限，这里只提示 token 数）
	info := map[string]any{
		"configured": len(toks) > 0,
		"tokens":     len(toks),
		"usedToday":  used,
		"dailyQuota": quota,
	}
	if quota > 0 {
		info["remaining"] = int64(quota) - used
	}
	return info
}

// ---------- 能力 1：小红书笔记详情（resource/v1/red/book/detail/get） ----------

func (s *Server) handleIstXhs(w http.ResponseWriter, r *http.Request) int {
	input := strings.TrimSpace(r.URL.Query().Get("url"))
	if input == "" {
		gwError(w, http.StatusBadRequest, "missing_url", "请填写小红书分享文案、短链或笔记链接")
		return http.StatusBadRequest
	}
	u, err := xhsExtractURL(input)
	if err != nil {
		gwError(w, http.StatusBadRequest, "bad_url", err.Error())
		return http.StatusBadRequest
	}
	// istero 要的是原始平台链接；discovery 链接也能被它接受，但 explore 更保险
	if i := strings.Index(u, "/discovery/item/"); i >= 0 {
		u = "https://www.xiaohongshu.com/explore/" + u[i+len("/discovery/item/"):]
	}
	ckey := "istxhs|" + u
	if e, ok := gwCacheGet(ckey); ok {
		writeIstCached(w, e)
		return e.status
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	q := "url=" + url.QueryEscape(u)
	data, status, err := s.istGet(ctx, "/resource/v1/red/book/detail/get", q)
	if err != nil {
		gwError(w, status, "istero_error", err.Error())
		return status
	}
	// istero 的 data 就是小红书原生笔记对象（imageList/user/interactInfo...），
	// 直接复用 xhsBuild 的口径转统一 JSON 3.0
	var note map[string]any
	if err := json.Unmarshal(data, &note); err != nil {
		gwError(w, http.StatusBadGateway, "istero_bad_data", "起零数据返回的数据无法解析")
		return http.StatusBadGateway
	}
	return s.istXhsRespond(w, r, note, ckey)
}

// istXhsRespond 把 istero 返回的笔记对象转成 JSON 3.0 并响应。
// 已知局限：istero 不返回 video/type 字段，视频笔记会被它当成封面图。补救：
// istero 结果拿到后，再用本站自研的 discovery 游客链路（不耗 istero 额度）解析同一条
// 笔记，拿全的视频/实况数据合并进来；自研失败时回退 istero 结果（图文笔记不受影响）。
func (s *Server) istXhsRespond(w http.ResponseWriter, r *http.Request, note map[string]any, ckey string) int {
	if len(note) == 0 {
		gwError(w, http.StatusBadGateway, "istero_empty", "起零数据返回了空笔记数据")
		return http.StatusBadGateway
	}
	if _, hasVideo := note["video"]; !hasVideo {
		s.mergeXhsLocal(r, note)
	}
	data := xhsBuild(note)
	if data["url"] == "" && len(data["images"].([]string)) == 0 {
		gwError(w, http.StatusNotFound, "no_media", "笔记里没有可解析的图片或视频")
		return http.StatusNotFound
	}
	data["extra"].(map[string]any)["source"] = "istero"
	body, _ := json.Marshal(map[string]any{"code": 200, "msg": "解析成功", "data": data})
	hdr := http.Header{}
	hdr.Set("Content-Type", "application/json; charset=utf-8")
	gwCachePut(ckey, http.StatusOK, hdr, body)
	writeIstOK(w, body)
	return http.StatusOK
}

// mergeXhsLocal 用自研解析链补全 istero 缺失的字段（video/type/livePhoto/部分 imageList 细节）。
// 只在自研成功时合并，失败保持 istero 原样。
func (s *Server) mergeXhsLocal(r *http.Request, note map[string]any) {
	input := strings.TrimSpace(r.URL.Query().Get("url"))
	if input == "" {
		return
	}
	u, err := xhsExtractURL(input)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	cookie := strings.TrimSpace(s.st.Settings().XhsCookie)
	if cookie == "" {
		cookie = strings.TrimSpace(os.Getenv("XHS_COOKIE"))
	}
	html, _, err := xhsFetch(ctx, u, "")
	if errors.Is(err, errXhsLogin) && cookie != "" {
		html, _, err = xhsFetch(ctx, u, cookie)
	}
	if err != nil {
		return
	}
	noteID := xStr(note, "noteId")
	if noteID == "" {
		if m := xhsIDRe.FindStringSubmatch(u); m != nil {
			noteID = m[1]
		}
	}
	local, err := xhsParseState(html, noteID)
	if err != nil {
		return
	}
	// 逐字段补：istero 缺啥补啥；type/video 以本地为准（istero 不返回这两个字段）
	for _, k := range []string{"type", "video", "noteId", "time", "lastUpdateTime"} {
		if v, ok := local[k]; ok && v != nil {
			note[k] = v
		}
	}
	if lv, ok := local["imageList"].([]any); ok && len(lv) > 0 {
		note["imageList"] = lv
	}
	if _, ok := note["user"]; !ok {
		note["user"] = local["user"]
	}
	if _, ok := note["interactInfo"]; !ok {
		note["interactInfo"] = local["interactInfo"]
	}
	if _, ok := note["tagList"]; !ok {
		note["tagList"] = local["tagList"]
	}
}

// ---------- 能力 2：全平台短视频解析 V2（resource/v2/video/analysis） ----------

func (s *Server) handleIstVideo(w http.ResponseWriter, r *http.Request) int {
	input := strings.TrimSpace(r.URL.Query().Get("url"))
	if input == "" {
		gwError(w, http.StatusBadRequest, "missing_url", "请填写短视频分享链接或文案")
		return http.StatusBadRequest
	}
	ckey := "istvid|" + input
	if e, ok := gwCacheGet(ckey); ok {
		writeIstCached(w, e)
		return e.status
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	q := "url=" + url.QueryEscape(input)
	data, status, err := s.istGet(ctx, "/resource/v2/video/analysis", q)
	if err != nil {
		gwError(w, status, "istero_error", err.Error())
		return status
	}
	var d struct {
		Title   string `json:"title"`
		Cover   string `json:"cover"`
		URL     string `json:"url"`
		IsVideo bool   `json:"isVideo"`
		Pics    []any  `json:"pics"`
		Formats []struct {
			Audio       string `json:"Audio"`
			QualityNote string `json:"QualityNote"`
			Size        int64  `json:"Size"`
			Vext        string `json:"Vext"`
			Video       string `json:"Video"`
		} `json:"formats"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		gwError(w, http.StatusBadGateway, "istero_bad_data", "起零数据返回的数据无法解析")
		return http.StatusBadGateway
	}
	kind := "video"
	if !d.IsVideo && len(d.Pics) > 0 {
		kind = "image"
	}
	var backups []map[string]any
	best := d.URL
	bestSize := int64(-1)
	for _, f := range d.Formats {
		if f.Video == "" {
			continue
		}
		backups = append(backups, map[string]any{
			"label": f.QualityNote, "quality": f.QualityNote,
			"url": f.Video, "size": f.Size, "format": f.Vext,
		})
		if f.Size > bestSize {
			best, bestSize = f.Video, f.Size
		}
	}
	if best == "" && len(backups) > 0 {
		best = backups[0]["url"].(string)
	}
	if best == "" && kind == "video" && len(d.Pics) > 0 {
		kind = "image"
	}
	images := []string{}
	for _, p := range d.Pics {
		if v, ok := p.(string); ok && v != "" {
			images = append(images, v)
		}
	}
	if kind == "image" && best != "" && len(images) == 0 {
		images = append(images, best)
	}
	cover := d.Cover
	if cover == "" && len(images) > 0 {
		cover = images[0]
	}
	if best == "" && len(images) == 0 {
		gwError(w, http.StatusNotFound, "no_media", "没有解析到可用的视频或图片")
		return http.StatusNotFound
	}
	out := map[string]any{
		"type": kind, "title": d.Title, "desc": "", "author": map[string]any{},
		"cover": cover, "url": best, "quality": "原画", "duration": 0,
		"size": bestSize, "size_label": "", "create_time": 0, "publish_time": "",
		"images": images, "live_photo": []map[string]any{}, "music": map[string]any{},
		"extra": map[string]any{"source": "istero"},
	}
	if len(backups) > 1 {
		out["video_backup"] = backups
	}
	body, _ := json.Marshal(map[string]any{"code": 200, "msg": "解析成功", "data": out})
	hdr := http.Header{}
	hdr.Set("Content-Type", "application/json; charset=utf-8")
	gwCachePut(ckey, http.StatusOK, hdr, body)
	writeIstOK(w, body)
	return http.StatusOK
}

// ---------- 响应辅助 ----------

// handleIstCheck 后台：逐个验证全部 Token。每个 token 调一次探测（假链接），
// 400=鉴权通过（参数被拒属预期）、403=token 无效、202=有效但余额耗尽。
func (s *Server) handleIstCheck(w http.ResponseWriter, r *http.Request) {
	cfg := s.st.Settings()
	toks := s.istTokenList(cfg)
	if len(toks) == 0 {
		writeErr(w, http.StatusBadRequest, "no_token", "尚未配置起零数据 Token")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	client := &http.Client{Transport: upstreamTransport, Timeout: 20 * time.Second}
	var results []map[string]any
	okCount := 0
	for i, tok := range toks {
		target := istBase + "/resource/v1/red/book/detail/get?url=" + url.QueryEscape("https://xhslink.com/probe-check")
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			continue
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Accept", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			results = append(results, map[string]any{"index": i + 1, "ok": false,
				"token": maskSecret(tok), "verdict": "无法连接 api.istero.com：" + err.Error()})
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		var env struct {
			Code    int64  `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &env)
		verdict, ok := "", false
		switch env.Code {
		case 200, 400:
			verdict, ok = "鉴权通过", true
		case 403:
			verdict = "token 无效或已过期"
		case 202:
			verdict, ok = "token 有效，但该账号余额/额度已用完", true
		default:
			verdict = "上游返回 " + strconv.FormatInt(env.Code, 10)
		}
		if ok {
			okCount++
		}
		results = append(results, map[string]any{"index": i + 1, "ok": ok,
			"token": maskSecret(tok), "verdict": verdict, "message": env.Message})
	}
	used, quota := s.istQuota()
	writeOK(w, map[string]any{
		"results":    results,
		"okCount":    okCount,
		"total":      len(toks),
		"quota":      s.istUpstreamInfo(),
		"usedToday":  used,
		"dailyQuota": quota,
	})
}

func writeIstOK(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Gateway", "istero")
	w.Header().Set("X-Cache", "MISS")
	w.Header().Set("X-Upstream", "istero")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func writeIstCached(w http.ResponseWriter, e gwCacheEntry) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Cache", "HIT")
	w.Header().Set("X-Upstream", "istero")
	w.WriteHeader(e.status)
	_, _ = w.Write(e.body)
}
