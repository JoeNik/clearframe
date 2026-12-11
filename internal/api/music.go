package api

import (
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// 音乐播放 / 下载代理。
//
// 网易云接口返回的地址有两种：
//  1. 直链：https://m801.music.126.net/....mp3
//  2. 跳转：https://music.163.com/song/media/outer/url?id=....mp3
//
// 第二种在版权受限时会返回网易云页面而不是音频；浏览器直接放进 <audio> 会报
// 格式错误，点击下载也会跳到网易云页面。这里统一由服务端取流：
//  - 只允许网易云音频域名，避免这个端点被拿来请求任意地址；
//  - 原样转发 Range，保证拖动进度条可用；
//  - 下载时加上 attachment，避免跨域 <a download> 被浏览器忽略。

const musicAudioMaxBytes int64 = 200 << 20

var musicAudioHTTPClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 25 * time.Second,
		ExpectContinueTimeout: time.Second,
		DisableCompression:    true,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if !isMusicAudioURL(req.URL) {
			return errors.New("redirect to disallowed host")
		}
		return nil
	},
}

func isMusicAudioURL(u *url.URL) bool {
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return false
	}
	if host == "music.163.com" || strings.HasSuffix(host, ".music.163.com") {
		// 只放行网易云的外链跳转路径，不代理歌曲页面和任意页面。
		return strings.HasPrefix(u.Path, "/song/media/")
	}
	if host == "music.126.net" || strings.HasSuffix(host, ".music.126.net") {
		return true
	}
	// 汽水音乐（抖音系 CDN）：各音质档音频都落在 *.365yg.com
	return strings.HasSuffix(host, ".365yg.com")
}

// isNeteaseHost 只有网易云的地址需要带 music.163.com 的 Referer；
// 汽水 CDN 不带 Referer 才能稳定返回 206。
func isNeteaseHost(u *url.URL) bool {
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	return host == "music.163.com" || strings.HasSuffix(host, ".music.163.com") ||
		host == "music.126.net" || strings.HasSuffix(host, ".music.126.net")
}

func isAudioContentType(ct string) bool {
	ct = strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	return strings.HasPrefix(ct, "audio/") ||
		ct == "application/octet-stream" ||
		ct == "application/vnd.apple.mpegurl" ||
		ct == "application/x-mpegurl"
}

func musicAudioExt(ct string) string {
	ct = strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	switch ct {
	case "audio/mpeg", "audio/mp3":
		return ".mp3"
	case "audio/mp4", "audio/x-m4a":
		return ".m4a"
	case "audio/flac", "audio/x-flac":
		return ".flac"
	case "audio/ogg":
		return ".ogg"
	case "audio/wav", "audio/x-wav":
		return ".wav"
	case "audio/aac":
		return ".aac"
	}
	return ""
}

func sanitizeDownloadName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 32 || r == 127:
			b.WriteRune('_')
		case strings.ContainsRune(`/\:*?"<>|`, r):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	name = strings.Trim(b.String(), " .")
	if name == "" || name == "." || name == ".." {
		return ""
	}
	// 文件名太长会撑爆响应头，也会让部分系统截断扩展名。
	runes := []rune(name)
	if len(runes) > 90 {
		name = string(runes[:90])
	}
	return name
}

func musicDownloadName(rawName string, target *url.URL, contentType string) string {
	name := sanitizeDownloadName(rawName)
	if name == "" {
		name = sanitizeDownloadName(path.Base(target.Path))
	}
	if name == "" {
		name = "music"
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".mp3", ".m4a", ".flac", ".ogg", ".wav", ".aac":
		// 已有音频扩展名，保持原样。
	default:
		if ext := musicAudioExt(contentType); ext != "" {
			name += ext
		}
	}
	return name
}

func copyMusicAudioHeaders(dst http.Header, src http.Header) {
	for _, key := range []string{
		"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges",
		"Last-Modified", "ETag",
	} {
		if value := src.Get(key); value != "" {
			dst.Set(key, value)
		}
	}
}

// handleMusicAudio GET/HEAD /api/public/music/audio?url=&download=1&name=
func (s *Server) handleMusicAudio(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeErr(w, http.StatusMethodNotAllowed, "method_not_allowed", "只支持 GET 或 HEAD")
		return
	}

	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if rawURL == "" {
		writeErr(w, http.StatusBadRequest, "missing_url", "缺少音频地址")
		return
	}
	target, err := url.Parse(rawURL)
	if err != nil || !isMusicAudioURL(target) {
		writeErr(w, http.StatusBadRequest, "bad_audio_url", "音频地址不受支持")
		return
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target.String(), nil)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_audio_url", "无法构造音频请求")
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 "+
		"(KHTML, like Gecko) Chrome/124.0 Safari/537.36")
	if isNeteaseHost(target) {
		req.Header.Set("Referer", "https://music.163.com/")
	}
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Encoding", "identity")
	if rng := strings.TrimSpace(r.Header.Get("Range")); rng != "" {
		req.Header.Set("Range", rng)
	} else if r.Method == http.MethodHead {
		// 部分 CDN 对 HEAD 支持不一致；用 1 字节 GET 做一次可用性探测。
		req.Header.Set("Range", "bytes=0-0")
	}
	if ir := strings.TrimSpace(r.Header.Get("If-Range")); ir != "" {
		req.Header.Set("If-Range", ir)
	}

	resp, err := musicAudioHTTPClient.Do(req)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "audio_unavailable", "音频暂时不可用，可能受版权限制或链接已过期")
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		writeErr(w, http.StatusNotFound, "audio_unavailable", "这首歌暂时没有可用的音频，可能受版权限制")
		return
	}
	contentType := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if contentType == "" {
		contentType = mime.TypeByExtension(path.Ext(target.Path))
	}
	// 网易云对受限歌曲会返回 200 + HTML 页面，不能把它当音频塞给播放器。
	if !isAudioContentType(contentType) {
		writeErr(w, http.StatusNotFound, "audio_unavailable", "这首歌暂时没有可用的音频，可能受版权限制")
		return
	}
	if resp.ContentLength > musicAudioMaxBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "audio_too_large", "音频文件过大")
		return
	}

	copyMusicAudioHeaders(w.Header(), resp.Header)
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "audio/mpeg")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")

	if r.URL.Query().Get("download") == "1" {
		name := musicDownloadName(r.URL.Query().Get("name"), target, contentType)
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}

	w.WriteHeader(resp.StatusCode)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.Copy(w, io.LimitReader(resp.Body, musicAudioMaxBytes+1))
}
