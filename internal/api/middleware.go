package api

import (
	"context"
	"log"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"jxivideo/internal/store"
)

type ctxKey string

const (
	ctxUser ctxKey = "user"
	ctxIP   ctxKey = "ip"
	ctxMeta ctxKey = "meta"
)

// requestMeta 是同一次请求内各 handler 与访问日志共享的可变草稿。
// accessLogMW 在请求开始放一个指针进 context，handler 可以补充
// 具体用户、动作、能力与解析目标，响应结束后统一落库。
type requestMeta struct {
	UserID   int64
	Username string
	Action   string
	Slug     string
	Target   string
}

func requestMetaOf(r *http.Request) *requestMeta {
	m, _ := r.Context().Value(ctxMeta).(*requestMeta)
	return m
}

func noteActor(r *http.Request, u store.User) {
	if m := requestMetaOf(r); m != nil {
		m.UserID = u.ID
		m.Username = u.Username
	}
}

func noteUsername(r *http.Request, username string) {
	if m := requestMetaOf(r); m != nil && strings.TrimSpace(username) != "" {
		m.Username = strings.TrimSpace(username)
	}
}

func noteAction(r *http.Request, action string) {
	if m := requestMetaOf(r); m != nil && action != "" {
		m.Action = action
	}
}

func noteSlug(r *http.Request, slug string) {
	if m := requestMetaOf(r); m != nil && slug != "" {
		m.Slug = slug
	}
}

func noteTarget(r *http.Request, target string) {
	if m := requestMetaOf(r); m != nil && strings.TrimSpace(target) != "" {
		m.Target = strings.TrimSpace(target)
	}
}

// ---------- 客户端 IP ----------

func (s *Server) clientIP(r *http.Request) string {
	if s.trustFwd {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if ip := strings.TrimSpace(parts[0]); ip != "" {
				return ip
			}
		}
		if xr := r.Header.Get("X-Real-IP"); xr != "" {
			return strings.TrimSpace(xr)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ---------- 限流 ----------

type bucket struct {
	tokens float64
	last   time.Time
}

type ipLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	lastGC  time.Time
}

func newIPLimiter() *ipLimiter {
	return &ipLimiter{buckets: make(map[string]*bucket), lastGC: time.Now()}
}

// allow 令牌桶：rate 每分钟补充数，burst 桶容量
func (l *ipLimiter) allow(key string, rate, burst int) bool {
	if rate <= 0 {
		return true
	}
	if burst <= 0 {
		burst = rate
	}
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: float64(burst), last: now}
		l.buckets[key] = b
	}
	elapsed := now.Sub(b.last).Seconds()
	b.tokens += elapsed * (float64(rate) / 60.0)
	if b.tokens > float64(burst) {
		b.tokens = float64(burst)
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (l *ipLimiter) gc() {
	l.mu.Lock()
	defer l.mu.Unlock()
	cut := time.Now().Add(-10 * time.Minute)
	for k, b := range l.buckets {
		if b.last.Before(cut) {
			delete(l.buckets, k)
		}
	}
}

// ---------- 登录防爆破 ----------

type loginGuard struct {
	mu    sync.Mutex
	fails map[string]*failState
}

type failState struct {
	count int
	until time.Time
}

func newLoginGuard() *loginGuard { return &loginGuard{fails: make(map[string]*failState)} }

func (g *loginGuard) blocked(ip string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	st, ok := g.fails[ip]
	if !ok {
		return false
	}
	return time.Now().Before(st.until)
}

func (g *loginGuard) fail(ip string, ban time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	st, ok := g.fails[ip]
	if !ok {
		st = &failState{}
		g.fails[ip] = st
	}
	st.count++
	if st.count >= 5 {
		st.until = time.Now().Add(ban)
		st.count = 0
	}
}

func (g *loginGuard) reset(ip string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.fails, ip)
}

func (g *loginGuard) gc() {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	for k, v := range g.fails {
		if v.until.Before(now) && v.count == 0 {
			delete(g.fails, k)
		}
	}
}

// ---------- 中间件 ----------

func (s *Server) recoverMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				// panic 必须留痕：值 + 完整堆栈，进 stdout 与轮转日志文件，
				// 否则线上只能看到一句「服务内部错误」无从排查
				log.Printf("PANIC %s %s ip=%s: %v\n%s",
					r.Method, r.URL.Path, s.clientIP(r), rec, debug.Stack())
				writeErr(w, http.StatusInternalServerError, "internal", "服务内部错误")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) securityMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), geolocation=(), payment=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		// 允许麦克风（音色工坊录音）与 blob 音频，其余收紧
		h.Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; "+
				"img-src 'self' data: blob: https:; media-src 'self' data: blob: https:; "+
				"connect-src 'self'; font-src 'self' data:; frame-ancestors 'self'; base-uri 'self'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}

		// 拦截常见扫描路径，减少无效攻击面
		p := strings.ToLower(r.URL.Path)
		for _, bad := range []string{"/wp-admin", "/wp-login", "/.env", "/.git", "/phpmyadmin",
			"/xmlrpc.php", "/vendor/", "/.aws", "/config.json", "/actuator"} {
			if strings.HasPrefix(p, bad) || strings.HasSuffix(p, ".php") {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}

		// 变更类请求校验 Origin，抵御 CSRF
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if origin := r.Header.Get("Origin"); origin != "" {
				if !sameOrigin(origin, r.Host) {
					writeErr(w, http.StatusForbidden, "csrf", "请求来源不合法")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func sameOrigin(origin, host string) bool {
	o := strings.TrimSuffix(strings.ToLower(origin), "/")
	o = strings.TrimPrefix(o, "https://")
	o = strings.TrimPrefix(o, "http://")
	return o == strings.ToLower(host)
}

type statusWriter struct {
	http.ResponseWriter
	status int
	n      int64
	// buf 保留响应前 4KB，用于写日志与行为监控摘要；音频等二进制响应
	// 会按 Content-Type 丢弃，不会落到日志里。
	buf []byte
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	n, err := w.ResponseWriter.Write(b)
	w.n += int64(n)
	if n > 0 {
		room := logRespLimit - len(w.buf)
		if room > 0 {
			if n < room {
				room = n
			}
			w.buf = append(w.buf, b[:room]...)
		}
	}
	return n, err
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *Server) accessLogMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 健康检查每 30 秒一次、静态资源每次刷新一批：不采集、不写库、不打日志。
		// 服务状态在行为监控页单独显示，避免心跳把真实请求淹没。
		if skipAccessLog(r) {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		meta := &requestMeta{}
		r = r.WithContext(context.WithValue(r.Context(), ctxMeta, meta))
		reqSummary := captureRequestBody(r)
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		ms := time.Since(start).Milliseconds()
		respSummary := summarizeResponse(sw.Header().Get("Content-Type"), sw.buf)

		user := ""
		if meta.Username != "" {
			user = " user=" + meta.Username
		}
		// 每请求一行进 stdout/文件；请求和响应摘要各占一行，均已脱敏、截断。
		log.Printf("%s %s %d %dms ip=%s%s", r.Method, r.URL.Path, sw.status, ms, s.clientIP(r), user)
		if reqSummary != "" {
			log.Printf("    req: %s", reqSummary)
		}
		if respSummary != "" {
			log.Printf("    resp: %s", respSummary)
		}

		act := activityAction(r, meta)
		// 监控页只有超管能打开，查看动作本身没有追溯价值，不写进行为台账。
		if act == "monitor_view" {
			return
		}

		entry := store.LogEntry{
			IP: s.clientIP(r), Method: r.Method, Path: r.URL.Path,
			Status: sw.status, Ms: ms, UA: r.UserAgent(),
			UserID: meta.UserID, Username: meta.Username,
			Action: act, Slug: meta.Slug, Target: meta.Target,
			Req: reqSummary, Resp: respSummary,
		}
		if strings.HasPrefix(r.URL.Path, "/v1/") {
			entry.Kind = "gw"
			s.st.AddLog(entry)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			entry.Kind = "api"
			if strings.HasPrefix(r.URL.Path, "/api/admin") {
				entry.Kind = "admin"
			} else if strings.HasPrefix(r.URL.Path, "/api/tts") {
				entry.Kind = "tts"
			} else if r.URL.Path == "/api/public/playground" {
				entry.Kind = "playground"
			}
			s.st.AddLog(entry)
			if entry.Kind == "playground" && sw.status < 400 {
				s.st.IncrCounter("calls_total", 1)
				s.st.IncrCounter("calls:"+time.Now().Format("2006-01-02"), 1)
			}
		}
	})
}

// activityAction 优先使用 handler 补充的具体动作，其次按路径归类。
func activityAction(r *http.Request, meta *requestMeta) string {
	if meta != nil && meta.Action != "" {
		return meta.Action
	}
	p := r.URL.Path
	m := r.Method
	switch {
	case p == "/api/auth/login":
		return "login"
	case p == "/api/auth/logout":
		return "logout"
	case p == "/api/auth/register":
		return "register"
	case p == "/api/auth/password":
		return "password_change"
	case p == "/api/auth/forgot-code":
		return "password_reset_request"
	case p == "/api/auth/reset-password":
		return "password_reset"
	case p == "/api/admin/activity":
		return "monitor_view"
	case p == "/api/admin/assets/delete":
		return "asset_delete"
	case p == "/api/admin/assets/audio":
		return "asset_audio"
	case p == "/api/admin/assets":
		return "asset_view"
	case p == "/api/admin/blocklist":
		if m == http.MethodPost {
			return "block_add"
		}
		if m == http.MethodDelete {
			return "block_remove"
		}
		return "block_view"
	case strings.HasPrefix(p, "/api/admin/blocklist/"):
		return "block_remove"
	case strings.HasPrefix(p, "/api/admin"):
		return "admin"
	case p == "/api/public/music/audio":
		if r.URL.Query().Get("download") == "1" {
			return "music_download"
		}
		return "music_play"
	case p == "/api/public/playground":
		return "playground"
	case strings.HasPrefix(p, "/api/tts/synthesize"):
		return "tts_synthesize"
	case p == "/api/tts/voices" && m == http.MethodPost:
		return "tts_clone"
	case p == "/api/tts/voice-design":
		return "tts_design"
	case strings.HasPrefix(p, "/api/tts/voice-design"):
		return "tts_design"
	case strings.HasPrefix(p, "/api/tts/voices"):
		return "tts_voice"
	case strings.HasPrefix(p, "/api/tts/renders"):
		if strings.Contains(p, "/download") {
			return "tts_download"
		}
		if m == http.MethodPost && (strings.Contains(p, "/delete") || strings.Contains(p, "/clear")) {
			return "tts_delete"
		}
		return "tts_renders"
	case strings.HasPrefix(p, "/api/tts"):
		return "tts_voice"
	case strings.HasPrefix(p, "/api/dy"):
		return "author"
	case strings.HasPrefix(p, "/v1/"):
		return "gateway_call"
	case strings.HasPrefix(p, "/api/public"):
		return "request"
	default:
		return "request"
	}
}

// blockMW 对公开入口执行持久化 IP 黑名单拦截。
// 后台与后台 API 保留访问能力，避免管理员误封自己的网络后无法解除；
// 登录入口也保留，管理员仍可从被限制的网络登录后台处理。
func (s *Server) blockMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		exempt := p == "/admin" || strings.HasPrefix(p, "/admin/") ||
			strings.HasPrefix(p, "/api/admin") ||
			p == "/api/auth/login" || p == "/console" ||
			strings.HasPrefix(p, "/assets/") || p == "/favicon.ico" ||
			p == "/robots.txt"
		if !exempt && s.st.BlockedIP(s.clientIP(r)) {
			noteAction(r, "blocked_ip")
			writeErr(w, http.StatusForbidden, "ip_blocked", "当前 IP 已被限制访问")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// limitMW 全局限流：普通接口按配置速率，登录接口额外收紧
func (s *Server) limitMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := s.st.Settings()
		ip := s.clientIP(r)

		// 请求体大小上限（网关自行控制，避免二次包裹）
		maxBytes := int64(cfg.MaxBodyMB) << 20
		if maxBytes <= 0 {
			maxBytes = 4 << 20
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !strings.HasPrefix(r.URL.Path, "/v1/") {
			r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
		}

		path := r.URL.Path
		switch {
		case path == "/api/auth/login":
			if !s.limiter.allow("login:"+ip, 10, 6) {
				writeErr(w, http.StatusTooManyRequests, "rate_limited", "尝试过于频繁，请稍后再试")
				return
			}
		case strings.HasPrefix(path, "/api/tts/synthesize"):
			if !s.limiter.allow("tts:"+ip, 20, 6) {
				writeErr(w, http.StatusTooManyRequests, "rate_limited", "合成请求过于频繁，请稍后再试")
				return
			}
		case strings.HasPrefix(path, "/api/public/playground"):
			if !s.limiter.allow("pg:"+ip, 40, 12) {
				writeErr(w, http.StatusTooManyRequests, "rate_limited", "调试请求过于频繁")
				return
			}
		case strings.HasPrefix(path, "/api/public/music/audio"):
			// 音频播放器会为拖动进度条发多次 Range 请求，单独给一个宽松一点的桶。
			if !s.limiter.allow("music:"+ip, 120, 30) {
				writeErr(w, http.StatusTooManyRequests, "rate_limited", "音频请求过于频繁，请稍后再试")
				return
			}
		case strings.HasPrefix(path, "/v1/"):
			// 网关：按 IP 令牌桶，速率沿用全局配置
			if !s.limiter.allow("gw:"+ip, cfg.RateLimitPerMin, cfg.RateLimitBurst) {
				gwError(w, http.StatusTooManyRequests, "rate_limited", "请求过于频繁，请稍后再试")
				return
			}
		case strings.HasPrefix(path, "/api/"):
			if !s.limiter.allow("api:"+ip, cfg.RateLimitPerMin, cfg.RateLimitBurst) {
				writeErr(w, http.StatusTooManyRequests, "rate_limited", "请求过于频繁，请稍后再试")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// ---------- 身份 ----------

func (s *Server) currentUser(r *http.Request) (store.User, bool) {
	if u, ok := r.Context().Value(ctxUser).(store.User); ok {
		noteActor(r, u)
		return u, true
	}
	c, err := r.Cookie("bpk_sid")
	if err != nil {
		return store.User{}, false
	}
	u, ok := s.st.SessionUser(c.Value)
	if !ok {
		return store.User{}, false
	}
	noteActor(r, u)
	return u, true
}

func isAdminRequest(s *Server, r *http.Request) bool {
	u, ok := s.currentUser(r)
	return ok && u.Role == "admin"
}

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := s.st.Settings()
		ip := s.clientIP(r)
		if len(cfg.AdminIPAllow) > 0 && !ipAllowed(ip, cfg.AdminIPAllow) {
			writeErr(w, http.StatusForbidden, "ip_denied", "当前 IP 不在后台白名单内")
			return
		}
		u, ok := s.currentUser(r)
		if !ok || u.Role != "admin" {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "请先登录管理员账号")
			return
		}
		if s.st.BlockedUser(u.ID, u.Username) {
			noteAction(r, "blocked_user")
			writeErr(w, http.StatusForbidden, "user_blocked", "该账号已被限制访问")
			return
		}
		// 使用默认密码的管理员：先改密，否则拒绝所有后台操作
		if u.MustChangePass {
			writeErr(w, http.StatusForbidden, "password_change_required", "首次登录请先修改默认密码")
			return
		}
		ctx := context.WithValue(r.Context(), ctxUser, u)
		next(w, r.WithContext(ctx))
	}
}

func ipAllowed(ip string, list []string) bool {
	host := ip
	if h, _, err := net.SplitHostPort(ip); err == nil {
		host = h
	}
	parsed := net.ParseIP(host)
	for _, item := range list {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if item == host {
			return true
		}
		if _, cidr, err := net.ParseCIDR(item); err == nil && parsed != nil && cidr.Contains(parsed) {
			return true
		}
	}
	return false
}

// ownerKey 返回音色归属标识：登录用户优先，否则游客 Cookie
func (s *Server) ownerKey(w http.ResponseWriter, r *http.Request) string {
	if u, ok := s.currentUser(r); ok {
		return "u:" + itoa64(u.ID)
	}
	if c, err := r.Cookie("bpk_guest"); err == nil && len(c.Value) >= 16 {
		return "g:" + c.Value
	}
	tok := randomToken(16)
	http.SetCookie(w, &http.Cookie{
		Name:     "bpk_guest",
		Value:    tok,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   30 * 24 * 3600,
	})
	return "g:" + tok
}

// ---------- 后台任务 ----------

func (s *Server) housekeeping() {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for range t.C {
		s.limiter.gc()
		s.guard.gc()
		s.st.PurgeSessions()
		s.st.PurgeEmailCodes()
		designCacheGC()
		cfg := s.st.Settings()
		s.st.PurgeOldRenders(cfg.TTS.KeepRenderDay)
		s.st.PurgeOldVoices(cfg.TTS.VoiceKeepDay)
		s.st.PurgeOldVoiceDemos(30)
		s.st.PurgeOldLogs(cfg.LogKeepDay)
		s.st.TrimLogs(50000)
	}
}
