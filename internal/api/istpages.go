package api

// 起零数据能力包：10 个常用接口的本站适配。
// 统一模式：/v1/ist/<slug> 本地能力 → istGet 调 istero → 转统一 JSON 3.0 输出。
// 每个 slug 是独立能力（独立文档/参数/额度统计），前端 cap.js 按 IST_PAGES 注册表渲染专属页面。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"jxivideo/internal/store"
)

// isIstSlug 判断是否为起零数据能力（istxhs / istvideo / 全部适配页）。
// 用途：能力可见性判断（总开关关闭后整体下线）。
func isIstSlug(slug string) bool {
	switch slug {
	case "istxhs", "istvideo":
		return true
	}
	_, ok := istPageBySlug(slug)
	return ok
}

// capVisible 判断某能力当前是否对前台开放：
// 起零数据走 IstEnabled；本站自研能力始终开放；其余上游转发能力走 UpstreamEnabled。
func capVisible(cfg store.Settings, it store.Interface) bool {
	if isIstSlug(it.Slug) {
		return cfg.IstEnabled
	}
	if it.IsLocal {
		return true
	}
	return cfg.UpstreamEnabled
}

// istPages 能力注册表：slug → istero 路径 + 说明（seed 用同一份生成接口定义）
type istPageDef struct {
	Slug   string
	Path   string
	Params []string // 参与转发的参数名
	Kind   string   // list(榜单) | table(行情/表格) | timeline(物流) | pager(分页) | image(二维码) | calc(换算) | schedule(节假日) | games(免费游戏)
}

var istPages = []istPageDef{
	{Slug: "baidutop", Path: "/resource/v1/baidu/top", Kind: "list"},
	{Slug: "qqnews", Path: "/resource/v1/tencent/news/top", Kind: "list"},
	{Slug: "goldprice", Path: "/resource/v1/gold/price", Kind: "table"},
	{Slug: "doubanmovie", Path: "/resource/v1/douban/recent/movie/top", Kind: "list"},
	{Slug: "epicfree", Path: "/resource/v1/epic/free/game", Params: []string{"lang"}, Kind: "games"},
	{Slug: "holiday", Path: "/resource/v1/hoilday/query", Params: []string{"year"}, Kind: "schedule"},
	{Slug: "kuaidi", Path: "/resource/v1/kuaidi/query", Params: []string{"com", "num"}, Kind: "timeline"},
	{Slug: "foodcal", Path: "/resource/v1/food/calorie/query", Params: []string{"food", "page"}, Kind: "pager"},
	{Slug: "qrcode", Path: "/resource/v1/qrcode/create", Params: []string{"text", "type"}, Kind: "image"},
	{Slug: "fxrate", Path: "/resource/v1/exchange/rate", Params: []string{"price", "form", "to"}, Kind: "calc"},
	// ---- 第二批 20 个 ----
	// 热榜/资讯
	{Slug: "dyhot", Path: "/resource/v1/douyin/top", Kind: "list"},
	{Slug: "bilihot", Path: "/resource/v1/bilibili/search/top", Kind: "list"},
	{Slug: "kshot", Path: "/resource/v1/kuaishou/top", Kind: "list"},
	{Slug: "tiebahot", Path: "/resource/v1/tieba/topic/hot", Kind: "list"},
	{Slug: "sohot", Path: "/resource/v1/360/top", Kind: "list"},
	{Slug: "wynews", Path: "/resource/v1/news/163/hot", Kind: "list"},
	// 生活/情报
	{Slug: "weather", Path: "/resource/v1/hefeng/weather", Params: []string{"city"}, Kind: "weather"},
	{Slug: "oilprice", Path: "/resource/v2/oilprice", Params: []string{"keyword"}, Kind: "oil"},
	{Slug: "boxoffice", Path: "/resource/v1/world/movie/top", Kind: "boxoffice"},
	{Slug: "steamfree", Path: "/resource/v1/ithome/steam/free/games", Kind: "news"},
	{Slug: "quake", Path: "/resource/v1/earthquak/data", Params: []string{"m", "startTime", "endTime", "page"}, Kind: "quake"},
	{Slug: "steamstats", Path: "/resource/v1/steam/online/data", Kind: "steamstats"},
	// 开发者
	{Slug: "md5", Path: "/resource/v1/md5/encode/data", Params: []string{"text"}, Kind: "md5"},
	{Slug: "sslcert", Path: "/resource/v1/ssl/verification", Params: []string{"domain"}, Kind: "ssl"},
	{Slug: "whois", Path: "/resource/v1/whois/query", Params: []string{"domain"}, Kind: "whois"},
	{Slug: "domaincheck", Path: "/resource/v1/domain/reg/status", Params: []string{"domain"}, Kind: "domain"},
	{Slug: "ipquery", Path: "/resource/v2/ip/query", Params: []string{"ip"}, Kind: "ip"},
	// 查询/工具
	{Slug: "university", Path: "/resource/v1/school/query/plus", Params: []string{"name", "page"}, Kind: "pager"},
	{Slug: "drivingexam", Path: "/resource/v1/drving/exam/bank", Params: []string{"keyword", "page"}, Kind: "exam"},
}

func istPageBySlug(slug string) (istPageDef, bool) {
	for _, d := range istPages {
		if d.Slug == slug {
			return d, true
		}
	}
	return istPageDef{}, false
}

// handleIstPage 统一入口：网关按接口记录的 Slug 分发进来，/v1/ist/<slug>
func (s *Server) handleIstPage(w http.ResponseWriter, r *http.Request) int {
	slug := r.URL.Path
	if i := strings.LastIndex(slug, "/"); i >= 0 {
		slug = slug[i+1:]
	}
	def, ok := istPageBySlug(slug)
	if !ok {
		gwError(w, http.StatusNotFound, "no_page", "能力不存在")
		return http.StatusNotFound
	}
	ckey := "istpage|" + slug + "|" + r.URL.RawQuery
	if e, ok := gwCacheGet(ckey); ok {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("X-Cache", "HIT")
		w.Header().Set("X-Upstream", "istero")
		w.WriteHeader(e.status)
		_, _ = w.Write(e.body)
		return e.status
	}
	// 组装 istero 查询串
	vals := url.Values{}
	for _, p := range def.Params {
		if v := strings.TrimSpace(r.URL.Query().Get(p)); v != "" {
			vals.Set(p, v)
		}
	}
	// 必填参数校验
	switch def.Slug {
	case "holiday":
		if vals.Get("year") == "" {
			vals.Set("year", fmt.Sprintf("%d", time.Now().Year()))
		}
	case "kuaidi":
		if vals.Get("num") == "" {
			gwError(w, http.StatusBadRequest, "missing_param", "请填写快递单号")
			return http.StatusBadRequest
		}
		if vals.Get("com") == "" {
			gwError(w, http.StatusBadRequest, "missing_param", "请填写快递公司编码（如 debang、yunda、zhongtong）")
			return http.StatusBadRequest
		}
	case "foodcal":
		if vals.Get("food") == "" {
			gwError(w, http.StatusBadRequest, "missing_param", "请填写食物名称")
			return http.StatusBadRequest
		}
	case "qrcode":
		if vals.Get("text") == "" {
			gwError(w, http.StatusBadRequest, "missing_param", "请填写要生成二维码的内容")
			return http.StatusBadRequest
		}
	case "fxrate":
		if vals.Get("price") == "" || vals.Get("form") == "" || vals.Get("to") == "" {
			gwError(w, http.StatusBadRequest, "missing_param", "金额、原始币种、目标币种都要填（如 500 / USD / CNY）")
			return http.StatusBadRequest
		}
	case "weather":
		if vals.Get("city") == "" {
			gwError(w, http.StatusBadRequest, "missing_param", "请填写城市名称（如 长沙）")
			return http.StatusBadRequest
		}
	case "oilprice":
		if vals.Get("keyword") == "" {
			gwError(w, http.StatusBadRequest, "missing_param", "请填写省份或城市名称（如 成都）")
			return http.StatusBadRequest
		}
	case "md5":
		if vals.Get("text") == "" {
			gwError(w, http.StatusBadRequest, "missing_param", "请填写要加密的内容")
			return http.StatusBadRequest
		}
	case "sslcert", "whois", "domaincheck":
		if vals.Get("domain") == "" {
			gwError(w, http.StatusBadRequest, "missing_param", "请填写域名（如 baidu.com）")
			return http.StatusBadRequest
		}
	case "ipquery":
		if vals.Get("ip") == "" {
			gwError(w, http.StatusBadRequest, "missing_param", "请填写 IP 地址")
			return http.StatusBadRequest
		}
	case "quake":
		// 不强制填写时间：留空时默认查最近 30 天，进入页面即可直接看数据
		if vals.Get("startTime") == "" {
			vals.Set("startTime", time.Now().AddDate(0, 0, -30).Format("2006-01-02"))
		}
		if vals.Get("endTime") == "" {
			vals.Set("endTime", time.Now().Format("2006-01-02"))
		}
		if vals.Get("page") == "" {
			vals.Set("page", "1")
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	data, status, err := s.istGet(ctx, def.Path, vals.Encode())
	if err != nil {
		gwError(w, status, "istero_error", err.Error())
		return status
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		gwError(w, http.StatusBadGateway, "istero_bad_data", "起零数据返回的数据无法解析")
		return http.StatusBadGateway
	}
	// data 可能是数组（榜单/行情）或对象（节假日/物流/分页/二维码/换算）。
	// 列表类输出统一条数截断到 50，防止榜单过长。
	if arr, ok := v.([]any); ok && len(arr) > 50 {
		v = arr[:50]
	}
	body, _ := json.Marshal(map[string]any{
		"code": 200, "msg": "查询成功",
		"data": map[string]any{"kind": def.Kind, "source": "istero", "items": v},
	})
	hdr := http.Header{}
	hdr.Set("Content-Type", "application/json; charset=utf-8")
	gwCachePut(ckey, http.StatusOK, hdr, body)
	writeIstOK(w, body)
	return http.StatusOK
}
