package api

// 小红书无水印解析（本地能力 xhsjx）。
// 思路参考 JoeanAmier/XHS-Downloader：请求笔记页 → 提取 window.__INITIAL_STATE__ →
// 由 fileId / urlDefault token 拼无水印图片，由 originVideoKey 拼原始视频。代码为独立实现。

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 游客可达路径是 /discovery/item（需移动端 UA）；/explore 需要 PC UA + 登录
const (
	xhsUAPC     = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/146.0.0.0 Safari/537.36"
	xhsUAMobile = "{{SECRET_qpu7bw2f}} (Linux; Android 14; 23127PN0CC Build/UKQ1.230804.001; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/126.0.0.0 Mobile Safari/537.36 XhsApp/9.57.0"
)

var (
	xhsLinkRe  = regexp.MustCompile(`https?://[^\s"'<>，。！]*(?:xhslink\.com|xiaohongshu\.com)[^\s"'<>，。！]*`)
	xhsIDRe    = regexp.MustCompile(`/(?:explore|discovery/item|item)/([0-9a-zA-Z]{24})`)
	xhsStateRe = regexp.MustCompile(`(?s)<script[^>]*>\s*window\.__INITIAL_STATE__\s*=\s*(.*?)</script>`)
)

var xhsClient = &http.Client{Transport: upstreamTransport, Timeout: 20 * time.Second}

// xhsExtractURL 从分享文案中取出小红书链接；只给 24 位笔记 ID 时补成 discovery 链接。
func xhsExtractURL(input string) (string, error) {
	input = strings.TrimSpace(input)
	if m := xhsLinkRe.FindString(input); m != "" {
		u := strings.TrimRight(m, ".,;)）】")
		// /explore 与 /item 都改走游客可达的 /discovery/item，query（xsec_token 等）原样保留
		if i := strings.Index(u, "/explore/"); i >= 0 {
			u = strings.Replace(u, "/explore/", "/discovery/item/", 1)
		}
		if i := strings.Index(u, "xiaohongshu.com/item/"); i >= 0 {
			u = strings.Replace(u, "xiaohongshu.com/item/", "xiaohongshu.com/discovery/item/", 1)
		}
		return u, nil
	}
	if len(input) == 24 && regexp.MustCompile(`^[0-9a-zA-Z]+$`).MatchString(input) {
		return "", errors.New("只有笔记 ID 不够：小红书要求分享参数（xsec_token），请在 App 里点「分享 → 复制链接」后再粘贴")
	}
	return "", errors.New("没有识别到小红书链接，请粘贴 App 分享文案、xhslink 短链或笔记链接")
}

var errXhsLogin = errors.New("xhs login required")

func xhsHost(h string) bool {
	h = strings.ToLower(h)
	return h == "xiaohongshu.com" || strings.HasSuffix(h, ".xiaohongshu.com")
}

// xhsFetch 请求笔记页；每一跳都对小红书域名补上 Cookie（xhslink→xiaohongshu 跨域时 Go 默认会丢弃），
// 一旦跳到 /login 立即停止并返回 errXhsLogin。
func xhsFetch(ctx context.Context, u, cookie string) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", "", err
	}
	client := &http.Client{Transport: xhsClient.Transport, Timeout: xhsClient.Timeout,
		CheckRedirect: func(nr *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("跳转次数过多")
			}
			if xhsHost(nr.URL.Host) && strings.HasPrefix(nr.URL.Path, "/login") {
				return errXhsLogin
			}
			if cookie != "" && xhsHost(nr.URL.Host) {
				nr.Header.Set("Cookie", cookie)
			}
			return nil
		}}
	if cookie != "" && xhsHost(req.URL.Host) {
		req.Header.Set("Cookie", cookie)
	}
	req.Header.Set("User-Agent", xhsUAMobile)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, errXhsLogin) {
			return "", "", errXhsLogin
		}
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", "", errors.New("小红书返回 HTTP " + strconv.Itoa(resp.StatusCode))
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", "", err
	}
	return string(b), resp.Request.URL.String(), nil
}

// ---------- 通用取值 ----------

func xGet(v any, path ...string) any {
	for _, k := range path {
		switch t := v.(type) {
		case map[string]any:
			v = t[k]
		case []any:
			i, err := strconv.Atoi(k)
			if err != nil || i < 0 || i >= len(t) {
				return nil
			}
			v = t[i]
		default:
			return nil
		}
	}
	return v
}

func xStr(v any, path ...string) string {
	switch t := xGet(v, path...).(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	return ""
}

func xNum(v any, path ...string) int64 {
	switch t := xGet(v, path...).(type) {
	case float64:
		return int64(t)
	case string:
		// 小红书计数可能是 "1.2万" 这样的文本，也可能是 "5,132" 千分位
		s := strings.TrimSpace(t)
		s = strings.ReplaceAll(s, ",", "")
		mul := 1.0
		if strings.HasSuffix(s, "万") {
			mul, s = 10000, strings.TrimSuffix(s, "万")
		} else if strings.HasSuffix(s, "亿") {
			mul, s = 1e8, strings.TrimSuffix(s, "亿")
		}
		f, err := strconv.ParseFloat(strings.TrimSuffix(s, "+"), 64)
		if err == nil {
			return int64(f * mul)
		}
	}
	return 0
}

func xArr(v any, path ...string) []any {
	a, _ := xGet(v, path...).([]any)
	return a
}

// ---------- 页面数据提取 ----------

// xhsParseState 从 HTML 中取最后一段 __INITIAL_STATE__ 并定位到笔记对象。
func xhsParseState(html, noteID string) (map[string]any, error) {
	ms := xhsStateRe.FindAllStringSubmatch(html, -1)
	if len(ms) == 0 {
		return nil, errors.New("页面中没有笔记数据：链接可能已失效、笔记被删除，或触发了平台风控")
	}
	text := strings.TrimSpace(ms[len(ms)-1][1])
	text = strings.TrimSuffix(text, ";")
	text = strings.NewReplacer("new Map([])", "[]", "new Set([])", "[]", ":undefined", ":null").Replace(text)
	var state map[string]any
	if err := json.Unmarshal([]byte(text), &state); err != nil {
		return nil, errors.New("笔记数据解析失败：" + err.Error())
	}
	// 手机端结构
	if n, ok := xGet(state, "noteData", "data", "noteData").(map[string]any); ok && len(n) > 0 {
		return n, nil
	}
	// PC 端结构：noteDetailMap[noteId].note，找不到对应 ID 时取任意非空项
	dm, _ := xGet(state, "note", "noteDetailMap").(map[string]any)
	if noteID != "" {
		if n, ok := xGet(dm, noteID, "note").(map[string]any); ok && len(n) > 0 {
			return n, nil
		}
	}
	for _, v := range dm {
		if n, ok := xGet(v, "note").(map[string]any); ok && xStr(n, "noteId") != "" {
			return n, nil
		}
	}
	return nil, errors.New("没有找到笔记内容：笔记可能仅自己可见、已删除，或需要登录查看")
}

func xhsImageToken(img any) string {
	if t := xStr(img, "fileId"); t != "" {
		return t
	}
	for _, k := range []string{"urlDefault", "urlPre", "url"} {
		u := xStr(img, k)
		parts := strings.Split(u, "/")
		if len(parts) > 5 {
			if t := strings.SplitN(strings.Join(parts[5:], "/"), "!", 2)[0]; t != "" {
				return t
			}
		}
	}
	return ""
}

func xhsStreamURL(item any) string {
	if u := xStr(item, "backupUrls", "0"); u != "" {
		return u
	}
	return xStr(item, "masterUrl")
}

func xhsLiveURL(img any) string {
	st, _ := xGet(img, "stream").(map[string]any)
	keys := make([]string, 0, len(st))
	for k := range st {
		keys = append(keys, k)
	}
	sort.Strings(keys) // h264 优先于 h265/av1，兼容性更好
	for _, k := range keys {
		if u := xhsStreamURL(xGet(st, k, "0")); u != "" {
			return u
		}
	}
	return ""
}

func xhsVideo(note map[string]any) (string, []map[string]any) {
	var backups []map[string]any
	st, _ := xGet(note, "video", "media", "stream").(map[string]any)
	var best any
	var bestH int64 = -1
	for codec, arr := range st {
		for _, it := range xArr(arr) {
			u := xhsStreamURL(it)
			if u == "" {
				continue
			}
			h := xNum(it, "height")
			backups = append(backups, map[string]any{
				"label": strconv.FormatInt(h, 10) + "p " + codec, "quality": strconv.FormatInt(h, 10) + "p",
				"url": u, "width": xNum(it, "width"), "height": h, "bit_rate": xNum(it, "videoBitrate"),
				"size": xNum(it, "size"), "codec": xStr(it, "videoCodec"), "format": xStr(it, "format"),
			})
			if h > bestH {
				best, bestH = it, h
			}
		}
	}
	sort.Slice(backups, func(i, j int) bool { return backups[i]["height"].(int64) > backups[j]["height"].(int64) })
	if k := xStr(note, "video", "consumer", "originVideoKey"); k != "" {
		return "https://sns-video-bd.xhscdn.com/" + k, backups
	}
	if best != nil {
		return xhsStreamURL(best), backups
	}
	return "", backups
}

// xhsBuild 把笔记对象转成统一 JSON 3.0 媒体对象。
func xhsBuild(note map[string]any) map[string]any {
	id := xStr(note, "noteId")
	imgs := xArr(note, "imageList")
	images := []string{}
	lives := []map[string]any{}
	for _, im := range imgs {
		t := xhsImageToken(im)
		if t == "" {
			continue
		}
		img := "https://sns-img-bd.xhscdn.com/" + t
		images = append(images, img)
		if lv := xhsLiveURL(im); lv != "" {
			lives = append(lives, map[string]any{"image": img, "video": lv})
		}
	}
	cover := ""
	if len(images) > 0 {
		cover = images[0]
	}
	kind, url := "image", ""
	var backups []map[string]any
	if xStr(note, "type") == "video" {
		kind = "video"
		url, backups = xhsVideo(note)
		images = []string{}
	} else if len(lives) > 0 {
		kind = "live"
	}
	tags := []string{}
	for _, t := range xArr(note, "tagList") {
		if n := xStr(t, "name"); n != "" {
			tags = append(tags, n)
		}
	}
	ct := xNum(note, "time") / 1000
	pub := ""
	if ct > 0 {
		pub = time.Unix(ct, 0).In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04:05")
	}
	nick := xStr(note, "user", "nickname")
	if nick == "" {
		nick = xStr(note, "user", "nickName")
	}
	like, cmt, share, coll := xNum(note, "interactInfo", "likedCount"), xNum(note, "interactInfo", "commentCount"),
		xNum(note, "interactInfo", "shareCount"), xNum(note, "interactInfo", "collectedCount")
	title := xStr(note, "title")
	desc := xStr(note, "desc")
	if title == "" {
		title = truncateRunes(desc, 40)
	}
	out := map[string]any{
		"type": kind, "title": title, "desc": desc,
		"author": map[string]any{"name": nick, "id": xStr(note, "user", "userId"), "avatar": xStr(note, "user", "avatar")},
		"cover":  cover, "url": url, "quality": "原画", "duration": xNum(note, "video", "capa", "duration"),
		"size": 0, "size_label": "", "create_time": ct, "publish_time": pub,
		"images": images, "live_photo": lives, "music": map[string]any{},
		"extra": map[string]any{
			"note_id": id, "note_url": "https://www.xiaohongshu.com/explore/" + id,
			"ip_location": xStr(note, "ipLocation"), "tags": tags,
			"statistics": map[string]any{"digg_count": like, "comment_count": cmt, "share_count": share, "collect_count": coll},
		},
	}
	if len(backups) > 0 {
		out["video_backup"] = backups
	}
	return out
}

func (s *Server) handleXhsjx(w http.ResponseWriter, r *http.Request) int {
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
	ckey := "xhsjx|" + u
	if e, ok := gwCacheGet(ckey); ok {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("X-Cache", "HIT")
		w.Header().Set("X-Gateway", "xhsjx")
		w.WriteHeader(e.status)
		_, _ = w.Write(e.body)
		return e.status
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	cookie := strings.TrimSpace(s.st.Settings().XhsCookie)
	if cookie == "" {
		cookie = strings.TrimSpace(os.Getenv("XHS_COOKIE"))
	}
	// 先以游客身份请求（移动 UA + /discovery/item 链路对 xhslink/app_share 链接放行），Cookie 只做兜底
	html, final, err := xhsFetch(ctx, u, "")
	triedCookie := false
	if errors.Is(err, errXhsLogin) && cookie != "" {
		html, final, err = xhsFetch(ctx, u, cookie)
		triedCookie = true
	}
	if errors.Is(err, errXhsLogin) {
		var msg string
		switch {
		case !strings.Contains(u, "xhslink.com") && !strings.Contains(u, "xsec_token="):
			msg = "该链接缺少分享参数（xsec_token），小红书要求登录：请在 App 里点「分享 → 复制链接」，粘贴完整分享文案或 xhslink 短链"
		case cookie != "":
			msg = "小红书拒绝了访问，且后台配置的 Cookie 已失效或被风控，请重新分享链接或让管理员更新 Cookie"
		default:
			msg = "小红书要求登录才能查看这条笔记（分享链接可能已过期）：请重新复制分享链接，或请管理员在后台「全局设置 → 上游接入」填写小红书 Cookie"
		}
		gwError(w, http.StatusServiceUnavailable, "login_required", msg)
		return http.StatusServiceUnavailable
	}
	if err != nil {
		gwError(w, http.StatusBadGateway, "fetch_error", "请求小红书失败："+err.Error())
		return http.StatusBadGateway
	}
	noteID := ""
	if m := xhsIDRe.FindStringSubmatch(final); m != nil {
		noteID = m[1]
	} else if m := xhsIDRe.FindStringSubmatch(u); m != nil {
		noteID = m[1]
	}
	note, err := xhsParseState(html, noteID)
	if err != nil && !triedCookie && cookie != "" {
		// 游客被风控时不一定 302 到 /login，也可能返回 200 空数据页（routeQuery.source=xhs_sec_server），只能靠 Cookie 兜底
		if html2, _, err2 := xhsFetch(ctx, u, cookie); err2 == nil {
			note, err = xhsParseState(html2, noteID)
		}
	}
	if err != nil {
		if strings.Contains(html, "xhs_sec_server") {
			gwError(w, http.StatusServiceUnavailable, "risk_control", "小红书风控拦截了这次游客访问，请稍后重试；管理员也可在后台配置小红书 Cookie 提高成功率")
			return http.StatusServiceUnavailable
		}
		gwError(w, http.StatusNotFound, "no_note", err.Error())
		return http.StatusNotFound
	}
	data := xhsBuild(note)
	if data["url"] == "" && len(data["images"].([]string)) == 0 {
		gwError(w, http.StatusNotFound, "no_media", "笔记里没有可解析的图片或视频")
		return http.StatusNotFound
	}
	body, _ := json.Marshal(map[string]any{"code": 200, "msg": "解析成功", "data": data})
	hdr := http.Header{}
	hdr.Set("Content-Type", "application/json; charset=utf-8")
	gwCachePut(ckey, http.StatusOK, hdr, body)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Gateway", "xhsjx")
	w.Header().Set("X-Cache", "MISS")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
	return http.StatusOK
}
