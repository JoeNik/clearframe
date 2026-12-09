package api

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strings"
)

// 静态资源是 embed.FS 里的文件，没有修改时间，http.FileServer 不会输出
// Last-Modified/ETag。浏览器遇到这种响应会按启发式规则缓存，升级后仍可能
// 继续跑旧 JS/CSS，表现为「后台改了开关，前台没反应」。这里做两件事：
//   1. 按内容哈希给资源加 ETag，并输出 no-cache，让浏览器每次校验版本；
//   2. 给 HTML 里的 /assets/... 引用拼上构建版本，强制换 URL。

var assetRefRe = regexp.MustCompile(`(?i)(src|href)="/assets/([^"?#]+)"`)

// assetVersion 计算全部静态资源的内容哈希，作为本二进制的前端版本号。
func assetVersion(fsys fs.FS) string {
	var names []string
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			names = append(names, p)
		}
		return nil
	})
	sort.Strings(names)
	h := sha256.New()
	for _, name := range names {
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			continue
		}
		h.Write([]byte(name))
		h.Write([]byte{0})
		h.Write(data)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// versionAssets 给 HTML 中的静态资源 URL 加版本查询参数。
func versionAssets(html []byte, ver string) []byte {
	if ver == "" {
		return html
	}
	return assetRefRe.ReplaceAllFunc(html, func(m []byte) []byte {
		sub := assetRefRe.FindSubmatch(m)
		if len(sub) != 3 {
			return m
		}
		return []byte(string(sub[1]) + `="/assets/` + string(sub[2]) + `?v=` + ver + `"`)
	})
}

// cacheAssets 为嵌入资源加 ETag 与协商缓存头。
func cacheAssets(fsys fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(fsys))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name != "" && name != "." {
			if data, err := fs.ReadFile(fsys, name); err == nil {
				sum := sha256.Sum256(data)
				etag := `"` + hex.EncodeToString(sum[:12]) + `"`
				w.Header().Set("ETag", etag)
				w.Header().Set("Cache-Control", "no-cache")
				if etagMatch(r.Header.Get("If-None-Match"), etag) {
					w.WriteHeader(http.StatusNotModified)
					return
				}
			}
		}
		fileServer.ServeHTTP(w, r)
	})
}

func etagMatch(header, etag string) bool {
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == etag || part == "*" {
			return true
		}
	}
	return false
}
