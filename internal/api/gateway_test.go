package api

import (
	"net/url"
	"strings"
	"testing"

	"jxivideo/internal/store"
)

func TestCanonicalDouyinURL(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "搜索页 modal_id",
			in:   "https://www.douyin.com/jingxuan/search/%E5%A6%88%E7%A5%96%E7%9A%84%E6%AF%8F%E4%B8%80%E5%A4%A9?aid=5558cf28-578b-401e-b6dd-33b83cf03ef8&modal_id=7712667316065133051&type=general",
			want: "https://www.douyin.com/video/7712667316065133051",
		},
		{
			name: "首页弹层 modal_id",
			in:   "https://www.douyin.com/?modal_id=7712667316065133051",
			want: "https://www.douyin.com/video/7712667316065133051",
		},
		{
			name: "aweme_id",
			in:   "https://www.douyin.com/search/%E5%A6%88%E7%A5%96?aweme_id=7712667316065133051",
			want: "https://www.douyin.com/video/7712667316065133051",
		},
		{
			name: "已作品直链不变",
			in:   "https://www.douyin.com/video/7712667316065133051",
			want: "https://www.douyin.com/video/7712667316065133051",
		},
		{
			name: "图文直链不变",
			in:   "https://www.douyin.com/note/7712667316065133051",
			want: "https://www.douyin.com/note/7712667316065133051",
		},
		{
			name: "非抖音",
			in:   "https://www.kuaishou.com/short-video/3xabc",
			want: "",
		},
		{
			name: "无作品 id",
			in:   "https://www.douyin.com/jingxuan/search/%E5%A6%88%E7%A5%96",
			want: "",
		},
		{
			name: "非数字 id",
			in:   "https://www.douyin.com/?modal_id=abc",
			want: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := canonicalDouyinURL(c.in); got != c.want {
				t.Fatalf("canonicalDouyinURL() = %q, want %q", got, c.want)
			}
		})
	}
}

func TestNormalizeParseQuery(t *testing.T) {
	it := store.Interface{Category: "parse", Slug: "dyjx"}
	raw := "url=" + url.QueryEscape("https://www.douyin.com/jingxuan/search/x?modal_id=7712667316065133051&type=general") + "&quality=hd"
	got := normalizeParseQuery(it, raw)
	q, err := url.ParseQuery(got)
	if err != nil {
		t.Fatal(err)
	}
	if want := "https://www.douyin.com/video/7712667316065133051"; q.Get("url") != want {
		t.Fatalf("url = %q, want %q", q.Get("url"), want)
	}
	if q.Get("quality") != "hd" {
		t.Fatalf("quality lost: %q", got)
	}

	other := store.Interface{Category: "data", Slug: "dytj"}
	if got := normalizeParseQuery(other, raw); got != raw {
		t.Fatalf("non-parse category was rewritten: %q", got)
	}
}

func TestExtractParseTarget(t *testing.T) {
	long := strings.Repeat("影", 1300)
	cases := []struct {
		name  string
		query string
		body  string
		want  string
	}{
		{
			name:  "查询串 url",
			query: "url=" + url.QueryEscape("https://v.douyin.com/example/") + "&quality=hd",
			want:  "https://v.douyin.com/example/",
		},
		{
			name:  "查询串 share_url",
			query: "share_url=" + url.QueryEscape("https://www.xiaohongshu.com/explore/abc"),
			want:  "https://www.xiaohongshu.com/explore/abc",
		},
		{
			name: "JSON body link",
			body: `{"link":"https://www.douyin.com/video/123","quality":"hd"}`,
			want: "https://www.douyin.com/video/123",
		},
		{
			name:  "查询串优先于 body",
			query: "url=" + url.QueryEscape("https://v.douyin.com/query/"),
			body:  `{"url":"https://v.douyin.com/body/"}`,
			want:  "https://v.douyin.com/query/",
		},
		{
			name: "超长链接截断",
			body: `{"content":"` + long + `"}`,
			want: strings.Repeat("影", 1200) + "…",
		},
		{
			name:  "没有目标",
			query: "quality=hd",
			body:  `{"quality":"hd"}`,
			want:  "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := extractParseTarget(c.query, []byte(c.body)); got != c.want {
				t.Fatalf("extractParseTarget() = %q, want %q", got, c.want)
			}
		})
	}
}
