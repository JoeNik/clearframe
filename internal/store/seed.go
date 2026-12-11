package store

func (s *Store) seed() error {
	if err := s.seedCategories(); err != nil {
		return err
	}
	if err := s.seedAds(); err != nil {
		return err
	}
	if err := s.seedInterfaces(); err != nil {
		return err
	}
	// 本站自实现的能力不走上游同步，老库升级后单独补种（只补缺，不覆盖管理员已有的修改）
	return s.seedLocalInterfaces()
}

func (s *Store) seedCategories() error {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM categories`).Scan(&n); err != nil || n > 0 {
		return err
	}
	cats := []Category{
		{Slug: "parse", Name: "视频解析", Icon: "video", Sort: 10},
		{Slug: "data", Name: "数据分析", Icon: "gauge", Sort: 20},
		{Slug: "tool", Name: "实用工具", Icon: "tool", Sort: 30},
	}
	for _, c := range cats {
		if _, err := s.UpsertCategory(c); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) seedAds() error {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM ad_slots`).Scan(&n); err != nil || n > 0 {
		return err
	}
	slots := []AdSlot{
		{Slot: "header", Name: "顶部横幅（全站）", Enabled: false,
			HTML: `<a class="ad-demo" href="#" target="_blank" rel="noopener"><span class="ad-tag">AD</span> 在这里投放你的广告位 · 支持任意 HTML / JS</a>`},
		{Slot: "hero", Name: "首页 Hero 下方", Enabled: false,
			HTML: `<a class="ad-demo" href="#" target="_blank" rel="noopener"><span class="ad-tag">AD</span> 首页黄金广告位 1200×90</a>`},
		{Slot: "list", Name: "接口列表内嵌（每 8 个卡片）", Enabled: false,
			HTML: `<a class="ad-demo" href="#" target="_blank" rel="noopener"><span class="ad-tag">AD</span> 信息流广告位</a>`},
		{Slot: "detail", Name: "接口详情页正文底部", Enabled: false,
			HTML: `<a class="ad-demo" href="#" target="_blank" rel="noopener"><span class="ad-tag">AD</span> 详情页广告位</a>`},
		{Slot: "sidebar", Name: "文档页右侧栏", Enabled: false,
			HTML: `<a class="ad-demo" href="#" target="_blank" rel="noopener"><span class="ad-tag">AD</span> 侧边栏广告 300×250</a>`},
		{Slot: "footer", Name: "页脚上方", Enabled: false,
			HTML: `<a class="ad-demo" href="#" target="_blank" rel="noopener"><span class="ad-tag">AD</span> 页脚广告位</a>`},
	}
	for _, a := range slots {
		if err := s.SaveAdSlot(a); err != nil {
			return err
		}
	}
	return nil
}

func p(name, typ string, required bool, def, desc string) Param {
	return Param{Name: name, Type: typ, Required: required, Default: def, Desc: desc}
}

// seedInterfaces 内置上游接口快照，用于离线首次启动；
// 联网后可在后台「从上游同步」刷新为最新清单。
func (s *Store) seedInterfaces() error {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM interfaces`).Scan(&n); err != nil || n > 0 {
		return err
	}
	list := []Interface{
		{
			Slug: "dyjx", Name: "抖音无水印解析【原画】", Category: "parse",
			Method: "GET", Path: "/v1/dyjx", UpstreamPath: "/api/dyjx",
			Summary:         "抖音去水印解析，支持解析图文、短视频和实况作品，支持短链接和长链接参数",
			Description:     "抖音视频/图集/实况无水印原画级解析，返回统一JSON格式3.0媒体对象，支持video_backup备选与作品统计。\n\n统一JSON格式3.0：业务成功码code=200，收到HTTP200不代表业务成功，必须检查JSON中的code；失败时data为[]。媒体对象含type/title/desc/author/cover/url/quality/duration/size/size_label/create_time/publish_time/images/live_photo/music/extra等16基础字段；视频可含video_backup备选。标识按字符串处理避免精度丢失；数值运算用size；比率已是[0,1]小数。未使用可选参数应省略或传空串，勿传数组/对象/null。",
			Params:          []Param{p("url", "string", true, "", "url 参数")},
			BodyExample:     "url=",
			ResponseExample: "{\n  \"code\": 200,\n  \"msg\": \"解析成功\",\n  \"data\": {\n    \"type\": \"video\",\n    \"title\": \"示例作品标题\",\n    \"desc\": \"示例作品描述\",\n    \"author\": {\n      \"name\": \"示例作者\",\n      \"id\": \"author_001\",\n      \"avatar\": \"https://example.com/avatar.jpg\"\n    },\n    \"cover\": \"https://example.com/cover.jpg\",\n    \"url\": \"https://example.com/video.mp4\",\n    \"quality\": \"1080p\",\n    \"duration\": 15,\n    \"size\": 10485760,\n    \"size_label\": \"10.00MB\",\n    \"create_time\": 1735660800,\n    \"publish_time\": \"2025-01-01 00:00:00\",\n    \"images\": [],\n    \"live_photo\": [],\n    \"video_backup\": [\n      {\n        \"label\": \"720p\",\n        \"quality\": \"720p\",\n        \"url\": \"https://example.com/video_720p.mp4\",\n        \"bit_rate\": 1200000,\n        \"width\": 1280,\n        \"height\": 720,\n        \"format\": \"mp4\",\n        \"codec\": \"h264\",\n        \"quality_type\": 4,\n        \"gear_name\": \"流畅\",\n        \"size\": 5242880,\n        \"size_label\": \"5.00MB\"\n      }\n    ],\n    \"music\": {\n      \"title\": \"示例音乐\",\n      \"author\": \"示例音乐作者\",\n      \"url\": \"https://example.com/music.mp3\",\n      \"cover\": \"https://example.com/music_cover.jpg\"\n    },\n    \"extra\": {\n      \"aweme_id\": \"1234567890123456789\",\n      \"create_time\": 1735660800,\n      \"is_top\": 0,\n      \"statistics\": {\n        \"play_count\": 10000,\n        \"digg_count\": 100,\n        \"comment_count\": 10,\n        \"share_count\": 30,\n        \"collect_count\": 20,\n        \"interact_count\": 140,\n        \"interact_rate\": 0.014,\n        \"finish_rate\": 0.6\n      }\n    }\n  }\n}",
			PricingMode:     "free", Price: 0.0, PriceUnit: "次",
			RequiresLogin: false, Status: "online", LatencyMs: 0, Popularity: 1000,
			Tags: []string{"去水印", "精选", "热门", "免费"}, Sort: 10,
		},
		{
			Slug: "svparse", Name: "短视频解析聚合", Category: "parse",
			Method: "GET", Path: "/v1/svparse", UpstreamPath: "/api/svparse",
			Summary:         "短视频解析聚合支持33+平台，包含抖音、快手、小红书、bilibili、油管、TikTok、西瓜视频、好看视频、微视、梨",
			Description:     "短视频解析聚合支持33+平台（抖音/快手/小红书/b站/油管/TikTok等），返回统一JSON格式3.0媒体对象。\n\n统一JSON格式3.0：业务成功码code=200，收到HTTP200不代表业务成功，必须检查JSON中的code；失败时data为[]。媒体对象含type/title/desc/author/cover/url/quality/duration/size/size_label/create_time/publish_time/images/live_photo/music/extra等16基础字段；视频可含video_backup备选。标识按字符串处理避免精度丢失；数值运算用size；比率已是[0,1]小数。未使用可选参数应省略或传空串，勿传数组/对象/null。",
			Params:          []Param{p("url", "string", true, "", "url 参数")},
			BodyExample:     "url=",
			ResponseExample: "{\n  \"code\": 200,\n  \"msg\": \"解析成功\",\n  \"data\": {\n    \"type\": \"video\",\n    \"title\": \"示例作品标题\",\n    \"desc\": \"示例作品描述\",\n    \"author\": {\n      \"name\": \"示例作者\",\n      \"id\": \"author_001\",\n      \"avatar\": \"https://example.com/avatar.jpg\"\n    },\n    \"cover\": \"https://example.com/cover.jpg\",\n    \"url\": \"https://example.com/video.mp4\",\n    \"quality\": \"1080p\",\n    \"duration\": 15,\n    \"size\": 10485760,\n    \"size_label\": \"10.00MB\",\n    \"create_time\": 1735660800,\n    \"publish_time\": \"2025-01-01 00:00:00\",\n    \"images\": [],\n    \"live_photo\": [],\n    \"video_backup\": [\n      {\n        \"label\": \"720p\",\n        \"quality\": \"720p\",\n        \"url\": \"https://example.com/video_720p.mp4\",\n        \"bit_rate\": 1200000,\n        \"width\": 1280,\n        \"height\": 720,\n        \"format\": \"mp4\",\n        \"codec\": \"h264\",\n        \"quality_type\": 4,\n        \"gear_name\": \"流畅\",\n        \"size\": 5242880,\n        \"size_label\": \"5.00MB\"\n      }\n    ],\n    \"music\": {\n      \"title\": \"示例音乐\",\n      \"author\": \"示例音乐作者\",\n      \"url\": \"https://example.com/music.mp3\",\n      \"cover\": \"https://example.com/music_cover.jpg\"\n    },\n    \"extra\": {\n      \"aweme_id\": \"1234567890123456789\",\n      \"create_time\": 1735660800,\n      \"is_top\": 0,\n      \"statistics\": {\n        \"play_count\": 10000,\n        \"digg_count\": 100,\n        \"comment_count\": 10,\n        \"share_count\": 30,\n        \"collect_count\": 20,\n        \"interact_count\": 140,\n        \"interact_rate\": 0.014,\n        \"finish_rate\": 0.6\n      }\n    }\n  }\n}",
			PricingMode:     "free", Price: 0.0, PriceUnit: "次",
			RequiresLogin: false, Status: "online", LatencyMs: 0, Popularity: 213,
			Tags: []string{"去水印", "精选", "热门", "免费"}, Sort: 20,
		},
		{
			Slug: "wxsph", Name: "微信视频号解析", Category: "parse",
			Method: "GET", Path: "/v1/wxsph", UpstreamPath: "/api/wxsph",
			Summary:         "微信视频号解析",
			Description:     "微信视频号解析，返回统一JSON格式3.0媒体对象。\n\n统一JSON格式3.0：业务成功码code=200，收到HTTP200不代表业务成功，必须检查JSON中的code；失败时data为[]。媒体对象含type/title/desc/author/cover/url/quality/duration/size/size_label/create_time/publish_time/images/live_photo/music/extra等16基础字段；视频可含video_backup备选。标识按字符串处理避免精度丢失；数值运算用size；比率已是[0,1]小数。未使用可选参数应省略或传空串，勿传数组/对象/null。",
			Params:          []Param{p("url", "string", true, "https://v.douyin.com/xxxxx/", "分享链接、短链接或作品ID字符串")},
			BodyExample:     "url=https://v.douyin.com/xxxxx/",
			ResponseExample: "{\n  \"code\": 200,\n  \"msg\": \"解析成功\",\n  \"data\": {\n    \"type\": \"video\",\n    \"title\": \"示例作品标题\",\n    \"desc\": \"示例作品描述\",\n    \"author\": {\n      \"name\": \"示例作者\",\n      \"id\": \"author_001\",\n      \"avatar\": \"https://example.com/avatar.jpg\"\n    },\n    \"cover\": \"https://example.com/cover.jpg\",\n    \"url\": \"https://example.com/video.mp4\",\n    \"quality\": \"1080p\",\n    \"duration\": 15,\n    \"size\": 10485760,\n    \"size_label\": \"10.00MB\",\n    \"create_time\": 1735660800,\n    \"publish_time\": \"2025-01-01 00:00:00\",\n    \"images\": [],\n    \"live_photo\": [],\n    \"video_backup\": [\n      {\n        \"label\": \"720p\",\n        \"quality\": \"720p\",\n        \"url\": \"https://example.com/video_720p.mp4\",\n        \"bit_rate\": 1200000,\n        \"width\": 1280,\n        \"height\": 720,\n        \"format\": \"mp4\",\n        \"codec\": \"h264\",\n        \"quality_type\": 4,\n        \"gear_name\": \"流畅\",\n        \"size\": 5242880,\n        \"size_label\": \"5.00MB\"\n      }\n    ],\n    \"music\": {\n      \"title\": \"示例音乐\",\n      \"author\": \"示例音乐作者\",\n      \"url\": \"https://example.com/music.mp3\",\n      \"cover\": \"https://example.com/music_cover.jpg\"\n    },\n    \"extra\": {\n      \"aweme_id\": \"1234567890123456789\",\n      \"create_time\": 1735660800,\n      \"is_top\": 0,\n      \"statistics\": {\n        \"play_count\": 10000,\n        \"digg_count\": 100,\n        \"comment_count\": 10,\n        \"share_count\": 30,\n        \"collect_count\": 20,\n        \"interact_count\": 140,\n        \"interact_rate\": 0.014,\n        \"finish_rate\": 0.6\n      }\n    }\n  }\n}",
			PricingMode:     "free", Price: 0.0, PriceUnit: "次",
			RequiresLogin: false, Status: "online", LatencyMs: 0, Popularity: 80,
			Tags: []string{"去水印", "精选", "热门", "免费"}, Sort: 30,
		},
		{
			Slug: "zjyh", Name: "某系列原画解析", Category: "parse",
			Method: "GET", Path: "/v1/zjyh", UpstreamPath: "/api/zjyh",
			Summary:         "某系列获取原画质视频链接",
			Description:     "某系列获取原画质视频，返回统一JSON格式3.0媒体对象。\n\n统一JSON格式3.0：业务成功码code=200，收到HTTP200不代表业务成功，必须检查JSON中的code；失败时data为[]。媒体对象含type/title/desc/author/cover/url/quality/duration/size/size_label/create_time/publish_time/images/live_photo/music/extra等16基础字段；视频可含video_backup备选。标识按字符串处理避免精度丢失；数值运算用size；比率已是[0,1]小数。未使用可选参数应省略或传空串，勿传数组/对象/null。",
			Params:          []Param{p("video_id", "string", true, "v0200fg10000d55b84vog65n0ej27qvg", "video_id 参数")},
			BodyExample:     "video_id=v0200fg10000d55b84vog65n0ej27qvg",
			ResponseExample: "{\n  \"code\": 200,\n  \"msg\": \"解析成功\",\n  \"data\": {\n    \"type\": \"video\",\n    \"title\": \"示例作品标题\",\n    \"desc\": \"示例作品描述\",\n    \"author\": {\n      \"name\": \"示例作者\",\n      \"id\": \"author_001\",\n      \"avatar\": \"https://example.com/avatar.jpg\"\n    },\n    \"cover\": \"https://example.com/cover.jpg\",\n    \"url\": \"https://example.com/video.mp4\",\n    \"quality\": \"1080p\",\n    \"duration\": 15,\n    \"size\": 10485760,\n    \"size_label\": \"10.00MB\",\n    \"create_time\": 1735660800,\n    \"publish_time\": \"2025-01-01 00:00:00\",\n    \"images\": [],\n    \"live_photo\": [],\n    \"video_backup\": [\n      {\n        \"label\": \"720p\",\n        \"quality\": \"720p\",\n        \"url\": \"https://example.com/video_720p.mp4\",\n        \"bit_rate\": 1200000,\n        \"width\": 1280,\n        \"height\": 720,\n        \"format\": \"mp4\",\n        \"codec\": \"h264\",\n        \"quality_type\": 4,\n        \"gear_name\": \"流畅\",\n        \"size\": 5242880,\n        \"size_label\": \"5.00MB\"\n      }\n    ],\n    \"music\": {\n      \"title\": \"示例音乐\",\n      \"author\": \"示例音乐作者\",\n      \"url\": \"https://example.com/music.mp3\",\n      \"cover\": \"https://example.com/music_cover.jpg\"\n    },\n    \"extra\": {\n      \"aweme_id\": \"1234567890123456789\",\n      \"create_time\": 1735660800,\n      \"is_top\": 0,\n      \"statistics\": {\n        \"play_count\": 10000,\n        \"digg_count\": 100,\n        \"comment_count\": 10,\n        \"share_count\": 30,\n        \"collect_count\": 20,\n        \"interact_count\": 140,\n        \"interact_rate\": 0.014,\n        \"finish_rate\": 0.6\n      }\n    }\n  }\n}",
			PricingMode:     "free", Price: 0.0, PriceUnit: "次",
			RequiresLogin: false, Status: "online", LatencyMs: 0, Popularity: 29,
			Tags: []string{"去水印", "精选", "热门", "免费"}, Sort: 40,
		},
		{
			Slug: "jimeng", Name: "即梦去水印解析", Category: "parse",
			Method: "GET", Path: "/v1/jimeng", UpstreamPath: "/api/jimeng",
			Summary:         "即梦ai视频去水印，支持隐藏和未发布的作品",
			Description:     "即梦AI视频/图片去水印解析，支持隐藏和未发布作品，返回统一JSON格式3.0媒体对象。\n\n统一JSON格式3.0：业务成功码code=200，收到HTTP200不代表业务成功，必须检查JSON中的code；失败时data为[]。媒体对象含type/title/desc/author/cover/url/quality/duration/size/size_label/create_time/publish_time/images/live_photo/music/extra等16基础字段；视频可含video_backup备选。标识按字符串处理避免精度丢失；数值运算用size；比率已是[0,1]小数。未使用可选参数应省略或传空串，勿传数组/对象/null。",
			Params:          []Param{p("url", "string", true, "https://jimeng.jianying.com/s/5I-I8pYkPFU/?t=8011", "url 参数")},
			BodyExample:     "url=https://jimeng.jianying.com/s/5I-I8pYkPFU/?t=8011",
			ResponseExample: "{\n  \"code\": 200,\n  \"msg\": \"解析成功\",\n  \"data\": {\n    \"type\": \"video\",\n    \"title\": \"示例作品标题\",\n    \"desc\": \"示例作品描述\",\n    \"author\": {\n      \"name\": \"示例作者\",\n      \"id\": \"author_001\",\n      \"avatar\": \"https://example.com/avatar.jpg\"\n    },\n    \"cover\": \"https://example.com/cover.jpg\",\n    \"url\": \"https://example.com/video.mp4\",\n    \"quality\": \"1080p\",\n    \"duration\": 15,\n    \"size\": 10485760,\n    \"size_label\": \"10.00MB\",\n    \"create_time\": 1735660800,\n    \"publish_time\": \"2025-01-01 00:00:00\",\n    \"images\": [],\n    \"live_photo\": [],\n    \"video_backup\": [\n      {\n        \"label\": \"720p\",\n        \"quality\": \"720p\",\n        \"url\": \"https://example.com/video_720p.mp4\",\n        \"bit_rate\": 1200000,\n        \"width\": 1280,\n        \"height\": 720,\n        \"format\": \"mp4\",\n        \"codec\": \"h264\",\n        \"quality_type\": 4,\n        \"gear_name\": \"流畅\",\n        \"size\": 5242880,\n        \"size_label\": \"5.00MB\"\n      }\n    ],\n    \"music\": {\n      \"title\": \"示例音乐\",\n      \"author\": \"示例音乐作者\",\n      \"url\": \"https://example.com/music.mp3\",\n      \"cover\": \"https://example.com/music_cover.jpg\"\n    },\n    \"extra\": {\n      \"aweme_id\": \"1234567890123456789\",\n      \"create_time\": 1735660800,\n      \"is_top\": 0,\n      \"statistics\": {\n        \"play_count\": 10000,\n        \"digg_count\": 100,\n        \"comment_count\": 10,\n        \"share_count\": 30,\n        \"collect_count\": 20,\n        \"interact_count\": 140,\n        \"interact_rate\": 0.014,\n        \"finish_rate\": 0.6\n      }\n    }\n  }\n}",
			PricingMode:     "free", Price: 0.0, PriceUnit: "次",
			RequiresLogin: false, Status: "online", LatencyMs: 0, Popularity: 7,
			Tags: []string{"去水印", "精选", "热门", "免费"}, Sort: 50,
		},
		{
			Slug: "doubao", Name: "豆包去水印解析", Category: "parse",
			Method: "GET", Path: "/v1/doubao", UpstreamPath: "/api/doubao",
			Summary:         "豆包对话生图、视频去水印解析",
			Description:     "豆包视频/图片去水印解析，返回统一JSON格式3.0媒体对象。\n\n统一JSON格式3.0：业务成功码code=200，收到HTTP200不代表业务成功，必须检查JSON中的code；失败时data为[]。媒体对象含type/title/desc/author/cover/url/quality/duration/size/size_label/create_time/publish_time/images/live_photo/music/extra等16基础字段；视频可含video_backup备选。标识按字符串处理避免精度丢失；数值运算用size；比率已是[0,1]小数。未使用可选参数应省略或传空串，勿传数组/对象/null。",
			Params:          []Param{p("url", "string", true, "https://www.doubao.com/video-sharing?source_type=mobile&share_id=52137621563288578&video_id=v0269cg10004d81f0ealjht1q4b4sacg", "url 参数")},
			BodyExample:     "url=https://www.doubao.com/video-sharing?source_type=mobile&share_id=52137621563288578&video_id=v0269cg10004d81f0ealjht1q4b4sacg",
			ResponseExample: "{\n  \"code\": 200,\n  \"msg\": \"解析成功\",\n  \"data\": {\n    \"type\": \"video\",\n    \"title\": \"示例作品标题\",\n    \"desc\": \"示例作品描述\",\n    \"author\": {\n      \"name\": \"示例作者\",\n      \"id\": \"author_001\",\n      \"avatar\": \"https://example.com/avatar.jpg\"\n    },\n    \"cover\": \"https://example.com/cover.jpg\",\n    \"url\": \"https://example.com/video.mp4\",\n    \"quality\": \"1080p\",\n    \"duration\": 15,\n    \"size\": 10485760,\n    \"size_label\": \"10.00MB\",\n    \"create_time\": 1735660800,\n    \"publish_time\": \"2025-01-01 00:00:00\",\n    \"images\": [],\n    \"live_photo\": [],\n    \"video_backup\": [\n      {\n        \"label\": \"720p\",\n        \"quality\": \"720p\",\n        \"url\": \"https://example.com/video_720p.mp4\",\n        \"bit_rate\": 1200000,\n        \"width\": 1280,\n        \"height\": 720,\n        \"format\": \"mp4\",\n        \"codec\": \"h264\",\n        \"quality_type\": 4,\n        \"gear_name\": \"流畅\",\n        \"size\": 5242880,\n        \"size_label\": \"5.00MB\"\n      }\n    ],\n    \"music\": {\n      \"title\": \"示例音乐\",\n      \"author\": \"示例音乐作者\",\n      \"url\": \"https://example.com/music.mp3\",\n      \"cover\": \"https://example.com/music_cover.jpg\"\n    },\n    \"extra\": {\n      \"aweme_id\": \"1234567890123456789\",\n      \"create_time\": 1735660800,\n      \"is_top\": 0,\n      \"statistics\": {\n        \"play_count\": 10000,\n        \"digg_count\": 100,\n        \"comment_count\": 10,\n        \"share_count\": 30,\n        \"collect_count\": 20,\n        \"interact_count\": 140,\n        \"interact_rate\": 0.014,\n        \"finish_rate\": 0.6\n      }\n    }\n  }\n}",
			PricingMode:     "free", Price: 0.0, PriceUnit: "次",
			RequiresLogin: false, Status: "online", LatencyMs: 0, Popularity: 2,
			Tags: []string{"去水印", "精选", "热门", "免费"}, Sort: 60,
		},
		{
			Slug: "ksjx", Name: "快手解析", Category: "parse",
			Method: "GET", Path: "/v1/ksjx", UpstreamPath: "/api/ksjx",
			Summary:         "快手视频、图集、实况去水印解析",
			Description:     "快手视频/图集/实况去水印解析，返回统一JSON格式3.0媒体对象。\n\n统一JSON格式3.0：业务成功码code=200，收到HTTP200不代表业务成功，必须检查JSON中的code；失败时data为[]。媒体对象含type/title/desc/author/cover/url/quality/duration/size/size_label/create_time/publish_time/images/live_photo/music/extra等16基础字段；视频可含video_backup备选。标识按字符串处理避免精度丢失；数值运算用size；比率已是[0,1]小数。未使用可选参数应省略或传空串，勿传数组/对象/null。",
			Params:          []Param{p("url", "string", true, "https://v.kuaishou.com/KAjGG5zb", "url 参数")},
			BodyExample:     "url=https://v.kuaishou.com/KAjGG5zb",
			ResponseExample: "{\n  \"code\": 200,\n  \"msg\": \"解析成功\",\n  \"data\": {\n    \"type\": \"video\",\n    \"title\": \"示例作品标题\",\n    \"desc\": \"示例作品描述\",\n    \"author\": {\n      \"name\": \"示例作者\",\n      \"id\": \"author_001\",\n      \"avatar\": \"https://example.com/avatar.jpg\"\n    },\n    \"cover\": \"https://example.com/cover.jpg\",\n    \"url\": \"https://example.com/video.mp4\",\n    \"quality\": \"1080p\",\n    \"duration\": 15,\n    \"size\": 10485760,\n    \"size_label\": \"10.00MB\",\n    \"create_time\": 1735660800,\n    \"publish_time\": \"2025-01-01 00:00:00\",\n    \"images\": [],\n    \"live_photo\": [],\n    \"video_backup\": [\n      {\n        \"label\": \"720p\",\n        \"quality\": \"720p\",\n        \"url\": \"https://example.com/video_720p.mp4\",\n        \"bit_rate\": 1200000,\n        \"width\": 1280,\n        \"height\": 720,\n        \"format\": \"mp4\",\n        \"codec\": \"h264\",\n        \"quality_type\": 4,\n        \"gear_name\": \"流畅\",\n        \"size\": 5242880,\n        \"size_label\": \"5.00MB\"\n      }\n    ],\n    \"music\": {\n      \"title\": \"示例音乐\",\n      \"author\": \"示例音乐作者\",\n      \"url\": \"https://example.com/music.mp3\",\n      \"cover\": \"https://example.com/music_cover.jpg\"\n    },\n    \"extra\": {\n      \"aweme_id\": \"1234567890123456789\",\n      \"create_time\": 1735660800,\n      \"is_top\": 0,\n      \"statistics\": {\n        \"play_count\": 10000,\n        \"digg_count\": 100,\n        \"comment_count\": 10,\n        \"share_count\": 30,\n        \"collect_count\": 20,\n        \"interact_count\": 140,\n        \"interact_rate\": 0.014,\n        \"finish_rate\": 0.6\n      }\n    }\n  }\n}",
			PricingMode:     "free", Price: 0.0, PriceUnit: "次",
			RequiresLogin: false, Status: "online", LatencyMs: 0, Popularity: 2,
			Tags: []string{"去水印", "精选", "热门", "免费"}, Sort: 70,
		},
		{
			Slug: "bilibili", Name: "bilibili解析", Category: "parse",
			Method: "GET", Path: "/v1/bilibili", UpstreamPath: "/api/bilibili",
			Summary:         "只能解析bilibili短视频,画质为1080，支持合集",
			Description:     "bilibili短视频解析(1080p)，支持合集，返回统一JSON格式3.0媒体对象。\n\n统一JSON格式3.0：业务成功码code=200，收到HTTP200不代表业务成功，必须检查JSON中的code；失败时data为[]。媒体对象含type/title/desc/author/cover/url/quality/duration/size/size_label/create_time/publish_time/images/live_photo/music/extra等16基础字段；视频可含video_backup备选。标识按字符串处理避免精度丢失；数值运算用size；比率已是[0,1]小数。未使用可选参数应省略或传空串，勿传数组/对象/null。",
			Params:          []Param{p("url", "string", true, "https://b23.tv/XhtfoyZ", "url 参数")},
			BodyExample:     "url=https://b23.tv/XhtfoyZ",
			ResponseExample: "{\n  \"code\": 200,\n  \"msg\": \"解析成功\",\n  \"data\": {\n    \"type\": \"video\",\n    \"title\": \"示例作品标题\",\n    \"desc\": \"示例作品描述\",\n    \"author\": {\n      \"name\": \"示例作者\",\n      \"id\": \"author_001\",\n      \"avatar\": \"https://example.com/avatar.jpg\"\n    },\n    \"cover\": \"https://example.com/cover.jpg\",\n    \"url\": \"https://example.com/video.mp4\",\n    \"quality\": \"1080p\",\n    \"duration\": 15,\n    \"size\": 10485760,\n    \"size_label\": \"10.00MB\",\n    \"create_time\": 1735660800,\n    \"publish_time\": \"2025-01-01 00:00:00\",\n    \"images\": [],\n    \"live_photo\": [],\n    \"video_backup\": [\n      {\n        \"label\": \"720p\",\n        \"quality\": \"720p\",\n        \"url\": \"https://example.com/video_720p.mp4\",\n        \"bit_rate\": 1200000,\n        \"width\": 1280,\n        \"height\": 720,\n        \"format\": \"mp4\",\n        \"codec\": \"h264\",\n        \"quality_type\": 4,\n        \"gear_name\": \"流畅\",\n        \"size\": 5242880,\n        \"size_label\": \"5.00MB\"\n      }\n    ],\n    \"music\": {\n      \"title\": \"示例音乐\",\n      \"author\": \"示例音乐作者\",\n      \"url\": \"https://example.com/music.mp3\",\n      \"cover\": \"https://example.com/music_cover.jpg\"\n    },\n    \"extra\": {\n      \"aweme_id\": \"1234567890123456789\",\n      \"create_time\": 1735660800,\n      \"is_top\": 0,\n      \"statistics\": {\n        \"play_count\": 10000,\n        \"digg_count\": 100,\n        \"comment_count\": 10,\n        \"share_count\": 30,\n        \"collect_count\": 20,\n        \"interact_count\": 140,\n        \"interact_rate\": 0.014,\n        \"finish_rate\": 0.6\n      }\n    }\n  }\n}",
			PricingMode:     "free", Price: 0.0, PriceUnit: "次",
			RequiresLogin: false, Status: "online", LatencyMs: 0, Popularity: 1,
			Tags: []string{"去水印", "精选", "热门", "免费"}, Sort: 80,
		},
		{
			Slug: "dydj", Name: "dy特别短的剧", Category: "parse",
			Method: "GET", Path: "/v1/dydj", UpstreamPath: "/api/dydj",
			Summary:         "支持获取视频视频原画，播放量等重要信息，比之前的标签数据多",
			Description:     "抖音短剧视频解析，支持获取视频原画及播放量等重要信息，返回统一JSON格式3.0媒体对象。\n\n统一JSON格式3.0：业务成功码code=200，收到HTTP200不代表业务成功，必须检查JSON中的code；失败时data为[]。媒体对象含type/title/desc/author/cover/url/quality/duration/size/size_label/create_time/publish_time/images/live_photo/music/extra等16基础字段；视频可含video_backup备选。标识按字符串处理避免精度丢失；数值运算用size；比率已是[0,1]小数。未使用可选参数应省略或传空串，勿传数组/对象/null。",
			Params:          []Param{p("url", "string", true, "https://v.douyin.com/TL8CAt2bOYE/", "url 参数")},
			BodyExample:     "url=https://v.douyin.com/TL8CAt2bOYE/",
			ResponseExample: "{\n  \"code\": 200,\n  \"msg\": \"解析成功\",\n  \"data\": {\n    \"type\": \"video\",\n    \"title\": \"示例作品标题\",\n    \"desc\": \"示例作品描述\",\n    \"author\": {\n      \"name\": \"示例作者\",\n      \"id\": \"author_001\",\n      \"avatar\": \"https://example.com/avatar.jpg\"\n    },\n    \"cover\": \"https://example.com/cover.jpg\",\n    \"url\": \"https://example.com/video.mp4\",\n    \"quality\": \"1080p\",\n    \"duration\": 15,\n    \"size\": 10485760,\n    \"size_label\": \"10.00MB\",\n    \"create_time\": 1735660800,\n    \"publish_time\": \"2025-01-01 00:00:00\",\n    \"images\": [],\n    \"live_photo\": [],\n    \"video_backup\": [\n      {\n        \"label\": \"720p\",\n        \"quality\": \"720p\",\n        \"url\": \"https://example.com/video_720p.mp4\",\n        \"bit_rate\": 1200000,\n        \"width\": 1280,\n        \"height\": 720,\n        \"format\": \"mp4\",\n        \"codec\": \"h264\",\n        \"quality_type\": 4,\n        \"gear_name\": \"流畅\",\n        \"size\": 5242880,\n        \"size_label\": \"5.00MB\"\n      }\n    ],\n    \"music\": {\n      \"title\": \"示例音乐\",\n      \"author\": \"示例音乐作者\",\n      \"url\": \"https://example.com/music.mp3\",\n      \"cover\": \"https://example.com/music_cover.jpg\"\n    },\n    \"extra\": {\n      \"aweme_id\": \"1234567890123456789\",\n      \"create_time\": 1735660800,\n      \"is_top\": 0,\n      \"statistics\": {\n        \"play_count\": 10000,\n        \"digg_count\": 100,\n        \"comment_count\": 10,\n        \"share_count\": 30,\n        \"collect_count\": 20,\n        \"interact_count\": 140,\n        \"interact_rate\": 0.014,\n        \"finish_rate\": 0.6\n      }\n    }\n  }\n}",
			PricingMode:     "free", Price: 0.0, PriceUnit: "次",
			RequiresLogin: false, Status: "online", LatencyMs: 0, Popularity: 0,
			Tags: []string{"去水印", "精选", "热门", "免费"}, Sort: 90,
		},
		{
			Slug: "dytj", Name: "抖音作品统计", Category: "data",
			Method: "GET", Path: "/v1/dytj", UpstreamPath: "/api/dytj",
			Summary:         "抖音作品统计",
			Description:     "抖音作品统计详情接口，返回近30条内当前作品的详细数据\n\n抖音作品统计接口（统一JSON格式3.0第6节）：业务成功码code=200。成功data仅有extra.statistics累计统计与statistics_trend逐日趋势，不含媒体字段与data.type。统计字段按可用性返回，缺失不等于0，明确0为有效值；标识按字符串处理避免精度丢失。成功至少需一个有效累计统计字段或一条有效日趋势。仅趋势可用时statistics可为{}。累计计数非负；日增量可为负勿取绝对值。比率已是[0,1]小数。数据无有效统计时返回业务错误，data为[]。",
			Params:          []Param{p("url", "string", false, "https://www.douyin.com/video/7699804945230384411", "作品链接、短链接、分享文案或作品ID字符串；与id至少提供一项"), p("id", "string", false, "7699804945230384411", "作品ID（15-22位、非0开头的十进制字符串）；与url至少提供一项，显式ID优先于url"), p("aweme_id", "string", false, "7699804945230384411", "同一作品ID的兼容参数名，可替代id；多个ID参数必须一致"), p("item_id", "string", false, "7699804945230384411", "同一作品ID的兼容参数名，可替代id"), p("key", "string", false, "YOUR_ACCESS_KEY", "访问密钥，仅用于URL查询参数；建议使用X-API-Key请求头，JSON请求体中的key不作为访问凭证")},
			BodyExample:     "",
			ResponseExample: "{\n  \"code\": 200,\n  \"msg\": \"查询成功-iga\",\n  \"data\": {\n    \"extra\": {\n      \"aweme_id\": \"7672341550441123122\",\n      \"statistics\": {\n        \"play_count\": 178484,\n        \"digg_count\": 2099,\n        \"comment_count\": 32,\n        \"collect_count\": 259,\n        \"share_count\": 81,\n        \"interact_count\": 2212,\n        \"interact_rate\": 0.0123\n      },\n      \"author_extra\": {\n        \"follower_count\": 104385\n      },\n      \"statistics_trend\": {\n        \"granularity\": \"day\",\n        \"start_date\": \"2026-08-10\",\n        \"end_date\": \"2026-09-08\",\n        \"days\": 30,\n        \"daily\": [\n          {\n            \"date\": \"2026-08-10\",\n            \"play_count\": 12851,\n            \"valid_play_count\": 11468,\n            \"digg_count\": 220,\n            \"comment_count\": 3,\n            \"share_count\": 7,\n            \"collect_count\": 23,\n            \"interact_count\": 230,\n            \"interact_rate\": 0.0178,\n            \"finish_rate\": 0.0237,\n            \"hot_score\": 22571\n          },\n          {\n            \"date\": \"2026-08-11\",\n            \"play_count\": 16576,\n            \"valid_play_count\": 9325,\n            \"digg_count\": 154,\n            \"comment_count\": 5,\n            \"share_count\": 1,\n            \"collect_count\": 19,\n            \"interact_count\": 160,\n            \"interact_rate\": 0.0096,\n            \"finish_rate\": 0.0742,\n            \"hot_score\": 23657\n          },\n          {\n            \"date\": \"2026-08-12\",\n            \"play_count\": 8928,\n            \"valid_play_count\": 5004,\n            \"digg_count\": 92,\n            \"comment_count\": 0,\n            \"share_count\": 0,\n            \"collect_count\": 10,\n            \"interact_count\": 92,\n            \"interact_rate\": 0.0103,\n            \"finish_rate\": 0.0745,\n            \"hot_score\": 13114\n          },\n          {\n            \"date\": \"2026-08-13\",\n            \"play_count\": 4558,\n            \"valid_play_count\": 3114,\n            \"digg_count\": 45,\n            \"comment_count\": 1,\n            \"share_count\": 2,\n            \"collect_count\": 4,\n            \"interact_count\": 48,\n            \"interact_rate\": 0.0105,\n            \"finish_rate\": 0.095,\n            \"hot_score\": 7908\n          },\n          {\n            \"date\": \"2026-08-14\",\n            \"play_count\": 3542,\n            \"valid_play_count\": 2151,\n            \"digg_count\": 38,\n            \"comment_count\": 0,\n            \"share_count\": 1,\n            \"collect_count\": 6,\n            \"interact_count\": 39,\n            \"interact_rate\": 0.011,\n            \"finish_rate\": 0.1417,\n            \"hot_score\": 6579\n          },\n          {\n            \"date\": \"2026-08-15\",\n            \"play_count\": 3544,\n            \"valid_play_count\": 2398,\n            \"digg_count\": 28,\n            \"comment_count\": 0,\n            \"share_count\": 3,\n            \"collect_count\": 8,\n            \"interact_count\": 31,\n            \"interact_rate\": 0.0087,\n            \"finish_rate\": 0.1597,\n            \"hot_score\": 7006\n          },\n          {\n            \"date\": \"2026-08-16\",\n            \"play_count\": 4882,\n            \"valid_play_count\": 3403,\n            \"digg_count\": 71,\n            \"comment_count\": 0,\n            \"share_count\": 4,\n            \"collect_count\": 9,\n            \"interact_count\": 75,\n            \"interact_rate\": 0.0153,\n            \"finish_rate\": 0.1298,\n            \"hot_score\": 8917\n          },\n          {\n            \"date\": \"2026-08-17\",\n            \"play_count\": 5842,\n            \"valid_play_count\": 3939,\n            \"digg_count\": 70,\n            \"comment_count\": 3,\n            \"share_count\": 7,\n            \"collect_count\": 17,\n            \"interact_count\": 80,\n            \"interact_rate\": 0.0136,\n            \"finish_rate\": 0.1231,\n            \"hot_score\": 10201\n          },\n          {\n            \"date\": \"2026-08-18\",\n            \"play_count\": 3927,\n            \"valid_play_count\": 2554,\n            \"digg_count\": 52,\n            \"comment_count\": -2,\n            \"share_count\": 0,\n            \"collect_count\": 1,\n            \"interact_count\": 50,\n            \"interact_\n…",
			PricingMode:     "free", Price: 0.0, PriceUnit: "次",
			RequiresLogin: false, Status: "online", LatencyMs: 0, Popularity: 0,
			Tags: []string{"去水印", "免费"}, Sort: 100,
		},
		{
			Slug: "bbhj", Name: "宝贝回家", Category: "tool",
			Method: "GET", Path: "/v1/bbhj", UpstreamPath: "/api/bbhj",
			Summary:         "宝贝回家  关爱儿童我们共同的责任",
			Description:     "宝贝回家  关爱儿童我们共同的责任，公益接口",
			Params:          []Param{},
			BodyExample:     "",
			ResponseExample: "{\n  \"source_url\": \"https://so.baobeihuijia.com/bbhj/contents/4/*.html\",\n  \"category_code\": \"4\",\n  \"category_name\": \"宝贝寻家\",\n  \"detail_id\": \"*\",\n  \"record_no\": \"*\",\n  \"name\": \"*\",\n  \"sex\": \"*\",\n  \"birth_date\": \"*\",\n  \"lost_height\": \"未知\",\n  \"lost_time\": \"*\",\n  \"lost_location\": \"*\",\n  \"current_location\": \"*\",\n  \"feature\": \"*\",\n  \"other_details\": \"*\",\n  \"registered_at\": \"*\",\n  \"volunteer\": \"*\",\n  \"lost_type\": \"\",\n  \"photo_url\": \"\",\n  \"has_photo\": false,\n  \"raw_fields\": {\n    \"寻亲类别\": \"宝贝寻家\",\n    \"失踪类型\": \"\",\n    \"寻亲编号\": \"*\",\n    \"姓名\": \"*\",\n    \"性别\": \"*\",\n    \"出生日期\": \"*\",\n    \"失踪时身高\": \"未知CM\",\n    \"失踪时间\": \"*\",\n    \"失踪地点\": \"*\",\n    \"失踪人所在地\": \"*\",\n    \"失踪者特征描述\": \"*\",\n    \"其他资料\": \"*\",\n    \"注册时间\": \"*\",\n    \"跟进志愿者\": \"\"\n  },\n  \"list_page\": *,\n  \"list_page_url\": \"https://so.baobeihuijia.com/bbhj/channels/*.html\",\n  \"list_registered_date\": \"*\",\n  \"list_image_url\": \"\"\n}",
			PricingMode:     "free", Price: 0.0, PriceUnit: "次",
			RequiresLogin: false, Status: "online", LatencyMs: 0, Popularity: 0,
			Tags: []string{"去水印", "精选", "热门", "免费"}, Sort: 110,
		},
		{
			Slug: "dola", Name: "dola去水印解析", Category: "parse",
			Method: "GET", Path: "/v1/dola", UpstreamPath: "/api/dola",
			Summary:         "dola去水印解析",
			Description:     "dola视频去水印解析，返回统一JSON格式3.0媒体对象。\n\n统一JSON格式3.0：业务成功码code=200，收到HTTP200不代表业务成功，必须检查JSON中的code；失败时data为[]。媒体对象含type/title/desc/author/cover/url/quality/duration/size/size_label/create_time/publish_time/images/live_photo/music/extra等16基础字段；视频可含video_backup备选。标识按字符串处理避免精度丢失；数值运算用size；比率已是[0,1]小数。未使用可选参数应省略或传空串，勿传数组/对象/null。",
			Params:          []Param{p("url", "string", true, "https://www.dola.com/thread/xQwpNNt8dYkgWIudL", "url 参数")},
			BodyExample:     "url=https://www.dola.com/thread/xQwpNNt8dYkgWIudL",
			ResponseExample: "{\n  \"code\": 200,\n  \"msg\": \"解析成功\",\n  \"data\": {\n    \"type\": \"video\",\n    \"title\": \"示例作品标题\",\n    \"desc\": \"示例作品描述\",\n    \"author\": {\n      \"name\": \"示例作者\",\n      \"id\": \"author_001\",\n      \"avatar\": \"https://example.com/avatar.jpg\"\n    },\n    \"cover\": \"https://example.com/cover.jpg\",\n    \"url\": \"https://example.com/video.mp4\",\n    \"quality\": \"1080p\",\n    \"duration\": 15,\n    \"size\": 10485760,\n    \"size_label\": \"10.00MB\",\n    \"create_time\": 1735660800,\n    \"publish_time\": \"2025-01-01 00:00:00\",\n    \"images\": [],\n    \"live_photo\": [],\n    \"video_backup\": [\n      {\n        \"label\": \"720p\",\n        \"quality\": \"720p\",\n        \"url\": \"https://example.com/video_720p.mp4\",\n        \"bit_rate\": 1200000,\n        \"width\": 1280,\n        \"height\": 720,\n        \"format\": \"mp4\",\n        \"codec\": \"h264\",\n        \"quality_type\": 4,\n        \"gear_name\": \"流畅\",\n        \"size\": 5242880,\n        \"size_label\": \"5.00MB\"\n      }\n    ],\n    \"music\": {\n      \"title\": \"示例音乐\",\n      \"author\": \"示例音乐作者\",\n      \"url\": \"https://example.com/music.mp3\",\n      \"cover\": \"https://example.com/music_cover.jpg\"\n    },\n    \"extra\": {\n      \"aweme_id\": \"1234567890123456789\",\n      \"create_time\": 1735660800,\n      \"is_top\": 0,\n      \"statistics\": {\n        \"play_count\": 10000,\n        \"digg_count\": 100,\n        \"comment_count\": 10,\n        \"share_count\": 30,\n        \"collect_count\": 20,\n        \"interact_count\": 140,\n        \"interact_rate\": 0.014,\n        \"finish_rate\": 0.6\n      }\n    }\n  }\n}",
			PricingMode:     "free", Price: 0.0, PriceUnit: "次",
			RequiresLogin: false, Status: "online", LatencyMs: 0, Popularity: 0,
			Tags: []string{"去水印", "精选", "热门", "免费"}, Sort: 120,
		},
		{
			Slug: "pipigx", Name: "皮皮搞笑去水印解析", Category: "parse",
			Method: "GET", Path: "/v1/pipigx", UpstreamPath: "/api/pipigx",
			Summary:         "皮皮搞笑无水印解析！",
			Description:     "皮皮搞笑视频无水印解析，返回统一JSON格式3.0媒体对象。\n\n统一JSON格式3.0：业务成功码code=200，收到HTTP200不代表业务成功，必须检查JSON中的code；失败时data为[]。媒体对象含type/title/desc/author/cover/url/quality/duration/size/size_label/create_time/publish_time/images/live_photo/music/extra等16基础字段；视频可含video_backup备选。标识按字符串处理避免精度丢失；数值运算用size；比率已是[0,1]小数。未使用可选参数应省略或传空串，勿传数组/对象/null。",
			Params:          []Param{p("url", "string", true, "https://h5.pipigx.com/pp/post/845304437502?zy_to=copy_link&share_count=1&m=68d879cb21cc61778b936b9458e65983&app=&type=post&did=b664d80b070ed4c8&mid=8519906662520&pid=845304437502", "url 参数")},
			BodyExample:     "url=https://h5.pipigx.com/pp/post/845304437502?zy_to=copy_link&share_count=1&m=68d879cb21cc61778b936b9458e65983&app=&type=post&did=b664d80b070ed4c8&mid=8519906662520&pid=845304437502",
			ResponseExample: "{\n  \"code\": 200,\n  \"msg\": \"解析成功\",\n  \"data\": {\n    \"type\": \"video\",\n    \"title\": \"示例作品标题\",\n    \"desc\": \"示例作品描述\",\n    \"author\": {\n      \"name\": \"示例作者\",\n      \"id\": \"author_001\",\n      \"avatar\": \"https://example.com/avatar.jpg\"\n    },\n    \"cover\": \"https://example.com/cover.jpg\",\n    \"url\": \"https://example.com/video.mp4\",\n    \"quality\": \"1080p\",\n    \"duration\": 15,\n    \"size\": 10485760,\n    \"size_label\": \"10.00MB\",\n    \"create_time\": 1735660800,\n    \"publish_time\": \"2025-01-01 00:00:00\",\n    \"images\": [],\n    \"live_photo\": [],\n    \"video_backup\": [\n      {\n        \"label\": \"720p\",\n        \"quality\": \"720p\",\n        \"url\": \"https://example.com/video_720p.mp4\",\n        \"bit_rate\": 1200000,\n        \"width\": 1280,\n        \"height\": 720,\n        \"format\": \"mp4\",\n        \"codec\": \"h264\",\n        \"quality_type\": 4,\n        \"gear_name\": \"流畅\",\n        \"size\": 5242880,\n        \"size_label\": \"5.00MB\"\n      }\n    ],\n    \"music\": {\n      \"title\": \"示例音乐\",\n      \"author\": \"示例音乐作者\",\n      \"url\": \"https://example.com/music.mp3\",\n      \"cover\": \"https://example.com/music_cover.jpg\"\n    },\n    \"extra\": {\n      \"aweme_id\": \"1234567890123456789\",\n      \"create_time\": 1735660800,\n      \"is_top\": 0,\n      \"statistics\": {\n        \"play_count\": 10000,\n        \"digg_count\": 100,\n        \"comment_count\": 10,\n        \"share_count\": 30,\n        \"collect_count\": 20,\n        \"interact_count\": 140,\n        \"interact_rate\": 0.014,\n        \"finish_rate\": 0.6\n      }\n    }\n  }\n}",
			PricingMode:     "free", Price: 0.0, PriceUnit: "次",
			RequiresLogin: false, Status: "online", LatencyMs: 0, Popularity: 0,
			Tags: []string{"去水印", "免费"}, Sort: 130,
		},
		{
			Slug: "domailcx", Name: "域名tools", Category: "tool",
			Method: "GET", Path: "/v1/domailcx", UpstreamPath: "/api/domailcx",
			Summary:         "各后缀域名价格查询",
			Description:     "域名价格查询工具，支持4种查询模式：按后缀查全部注册商报价、按注册商查全部后缀报价、单点询价、优惠查询；返回注册/续费/转入价格并自动换算人民币。\n\n参数组合：domain+order=按后缀查全部注册商；registrar+order=按注册商查全部后缀；registrar+domain=单点询价；registrar+domain+order=查优惠。价格优先使用*_cny人民币字段；n/a代表该注册商不适用该业务；业务码100=成功，非100读取msg。",
			Params:          []Param{p("domain", "string", false, "com", "域名后缀，大小写不敏感；预设常用后缀：com / net / org / io / cn / top / xyz / online / shop / vip / cc / me 等，任意后缀均可查询"), p("registrar", "string", false, "aliyun", "注册商代码，预设常用：aliyun(阿里云) / tencent(腾讯云) / huawei(华为云) / godaddy / namecheap / cloudflare 等；完整代码见注册商列表接口"), p("order", "string", false, "register", "业务类型（预设可选值）：register=注册 / renew=续费 / transfer=转入；同时作为列表排序维度"), p("limit", "int", false, "20", "分页单页条数，预设可选：10 / 20 / 50 / 100；不传则返回全部数据"), p("page", "int", false, "1", "分页页码，从1开始，配合 limit 翻页使用")},
			BodyExample:     "",
			ResponseExample: "{\n  \"code\": 100,\n  \"data\": {\n    \"page\": 1,\n    \"count\": 20,\n    \"total\": 120,\n    \"price\": [\n      {\n        \"registrar\": \"aliyun\",\n        \"registrarname\": \"阿里云\",\n        \"registrarweb\": \"https://wanwang.aliyun.com\",\n        \"register\": \"65.00\",\n        \"renew\": \"69.00\",\n        \"transfer\": \"55.00\",\n        \"register_cny\": 65,\n        \"renew_cny\": 69,\n        \"transfer_cny\": 55,\n        \"currency\": \"cny\",\n        \"currencyname\": \"元\",\n        \"currencytype\": \"人民币\",\n        \"promocode\": {\n          \"register\": true,\n          \"renew\": false,\n          \"transfer\": false\n        },\n        \"updatedtime\": \"2026-09-01 12:00:00\"\n      }\n    ]\n  }\n}",
			PricingMode:     "free", Price: 0.0, PriceUnit: "次",
			RequiresLogin: false, Status: "online", LatencyMs: 0, Popularity: 0,
			Tags: []string{"去水印", "精选", "热门", "免费"}, Sort: 140,
		},
	}
	list = append(list, dyzzInterface())
	for _, it := range list {
		if _, err := s.SaveInterface(it); err != nil {
			return err
		}
	}
	return nil
}

// dyzzInterface 本站自实现的本地能力：「抖音作者作品分析」。
// 不依赖上游接口市场，走旁挂的抖音数据服务，升级老库时由 seedLocalInterfaces 补种。
func dyzzInterface() Interface {
	return Interface{
		Slug: "dyzz", Name: "抖音作者作品分析", Category: "data",
		Method: "GET", Path: "/v1/dyzz", UpstreamPath: "/v1/dyzz",
		Summary:     "粘贴作者主页链接，自动拉取全部作品并逐条统计点赞/评论/分享/收藏",
		Description: "输入作者主页链接（App 内分享主页复制）或分享文案，本站自动解析作者标识并翻页拉取其公开作品列表，每条作品带点赞、评论、分享、收藏数据与作品链接，并输出汇总指标，免去逐个复制作品链接。\n\n由本站直连旁挂的抖音数据服务（Douyin_TikTok_Download_API）实现，不经上游转发。limit 为最多拉取条数（默认 50，上限 200）。\n\n数据口径：抖音 web 通道不提供真实播放量，本能力只统计点赞/评论/分享/收藏；单作品的播放量与 30 天逐日趋势请用「抖音作品统计」对单个作品查询。若数据服务临时被平台风控，稍后重试即可。",
		Params: []Param{
			p("url", "string", true, "", "作者主页链接、主页分享文案或 sec_uid；注意不是单条作品链接"),
			p("limit", "int", false, "50", "最多拉取的作品条数，默认 50，上限 200"),
		},
		BodyExample:     "url=https://v.douyin.com/xxxxxx/&limit=50",
		ResponseExample: "{\n  \"code\": 200,\n  \"msg\": \"查询成功\",\n  \"data\": {\n    \"sec_uid\": \"MS4wLjABAAAA...\",\n    \"author\": {\n      \"sec_uid\": \"MS4wLjABAAAA...\",\n      \"nickname\": \"示例作者\",\n      \"avatar\": \"https://...\",\n      \"signature\": \"...\",\n      \"follower_count\": 104385,\n      \"aweme_count\": 320,\n      \"total_favorited\": 1234567\n    },\n    \"videos\": [\n      {\n        \"aweme_id\": \"7587074832588655881\",\n        \"title\": \"示例作品标题\",\n        \"desc\": \"示例作品描述\",\n        \"kind\": \"video\",\n        \"url\": \"https://www.douyin.com/video/7587074832588655881\",\n        \"cover\": \"https://...\",\n        \"create_time\": 1769089903,\n        \"duration\": 15,\n        \"stats\": {\n          \"digg_count\": 2099,\n          \"comment_count\": 32,\n          \"share_count\": 81,\n          \"collect_count\": 259\n        }\n      }\n    ],\n    \"summary\": {\n      \"video_count\": 50,\n      \"total_digg\": 58231,\n      \"total_comment\": 1204,\n      \"total_share\": 903,\n      \"total_collect\": 4102,\n      \"avg_digg\": 1164,\n      \"latest_time\": 1769089903,\n      \"earliest_time\": 1735660800,\n      \"top_aweme_id\": \"7587074832588655881\",\n      \"top_title\": \"示例作品标题\",\n      \"top_digg\": 2099,\n      \"pages\": 3,\n      \"truncated\": false\n    },\n    \"source\": \"v4\"\n  }\n}",
		PricingMode:     "free", Price: 0.0, PriceUnit: "次",
		RequiresLogin: false, Status: "online", LatencyMs: 0, Popularity: 0,
		Tags: []string{"数据分析", "批量"}, Sort: 105,
		IsLocal: true,
	}
}

// xhsjxInterface 本站自实现的本地能力：「小红书无水印解析」，直连小红书笔记页解析。
func xhsjxInterface() Interface {
	return Interface{
		Slug: "xhsjx", Name: "小红书无水印解析", Category: "parse",
		Method: "GET", Path: "/v1/xhsjx", UpstreamPath: "/v1/xhsjx",
		Summary:         "小红书图文、视频、实况笔记无水印解析，支持分享文案、xhslink 短链和笔记链接",
		Description:     "粘贴小红书 App 分享文案、xhslink 短链、笔记链接或 24 位笔记 ID，返回无水印原图、实况视频、原始视频及多画质备选，附作者与点赞/评论/收藏/分享数据。\n\n由本站直连小红书笔记页解析，不经上游转发，返回统一JSON格式3.0（与抖音解析一致）。仅支持公开笔记；仅自己可见或需登录的笔记无法解析。若平台临时风控，稍后重试即可。",
		Params:          []Param{p("url", "string", true, "", "小红书分享文案、短链、笔记链接或笔记 ID")},
		BodyExample:     "url=http://xhslink.com/a/xxxxxx",
		ResponseExample: "{\n  \"code\": 200,\n  \"msg\": \"解析成功\",\n  \"data\": {\n    \"type\": \"image\",\n    \"title\": \"示例笔记\",\n    \"desc\": \"示例描述\",\n    \"author\": {\"name\": \"示例作者\", \"id\": \"user_001\", \"avatar\": \"https://...\"},\n    \"cover\": \"https://sns-img-bd.xhscdn.com/...\",\n    \"url\": \"\",\n    \"images\": [\"https://sns-img-bd.xhscdn.com/...\"],\n    \"live_photo\": [],\n    \"publish_time\": \"2025-01-01 00:00:00\",\n    \"extra\": {\"note_id\": \"64b0...\", \"tags\": [\"旅行\"], \"statistics\": {\"digg_count\": 12000, \"comment_count\": 10, \"share_count\": 3, \"collect_count\": 50}}\n  }\n}",
		PricingMode:     "free", Price: 0.0, PriceUnit: "次",
		RequiresLogin: false, Status: "online", LatencyMs: 0, Popularity: 0,
		Tags: []string{"去水印", "免费"}, Sort: 15,
		IsLocal: true,
	}
}

// istXhsInterface 起零数据（api.istero.com）上游能力：「小红书笔记详情」。
// 由本站包装转发：鉴权/额度/统一输出都在本站网关完成，Token 不下发。
func istXhsInterface() Interface {
	return Interface{
		Slug: "istxhs", Name: "小红书笔记详情【起零数据】", Category: "parse",
		Method: "GET", Path: "/v1/istxhs", UpstreamPath: "/v1/istxhs",
		Summary:         "经起零数据通道解析小红书笔记，作为本站自研解析的备用线路",
		Description:     "粘贴小红书分享文案、xhslink 短链或笔记链接，经上游「起零数据」(api.istero.com) 解析笔记的标题、描述、图片列表、作者与互动数据，返回统一 JSON 3.0 格式。\n\n与「小红书无水印解析」（本站自研、不耗额度）互为备份：自研线路被平台风控时可切换本能力。本能力消耗起零数据每日额度，额度用尽当天会提示暂停使用。",
		Params:          []Param{p("url", "string", true, "", "小红书分享文案、短链或笔记链接")},
		BodyExample:     "url=http://xhslink.com/a/xxxxxx",
		ResponseExample: "{\n  \"code\": 200,\n  \"msg\": \"解析成功\",\n  \"data\": {\n    \"type\": \"image\",\n    \"title\": \"示例笔记\",\n    \"desc\": \"示例描述\",\n    \"author\": {\"name\": \"示例作者\", \"id\": \"user_001\", \"avatar\": \"https://...\"},\n    \"cover\": \"https://...\",\n    \"images\": [\"https://...\"],\n    \"extra\": {\"source\": \"istero\", \"statistics\": {\"digg_count\": 1200}}\n  }\n}",
		PricingMode:     "free", Price: 0.0, PriceUnit: "次",
		RequiresLogin: false, Status: "online", LatencyMs: 0, Popularity: 0,
		Tags: []string{"去水印", "起零数据"}, Sort: 16,
		IsLocal: true,
	}
}

// istVideoInterface 起零数据上游能力：「全平台短视频解析 V2」。
func istVideoInterface() Interface {
	return Interface{
		Slug: "istvideo", Name: "全平台短视频解析 V2【起零数据】", Category: "parse",
		Method: "GET", Path: "/v1/istvideo", UpstreamPath: "/v1/istvideo",
		Summary:         "经起零数据通道解析抖音/快手等上百款平台短视频，多清晰度备选",
		Description:     "粘贴短视频分享链接或文案，经上游「起零数据」(api.istero.com) 的全平台解析 V2 接口解析，覆盖上百款主流平台，返回无水印视频直链、封面、图集与多清晰度备选线路，统一 JSON 3.0 格式。\n\n与站内各平台自研/常规解析通道互为备份。本能力消耗起零数据每日额度，额度用尽当天会提示暂停使用。",
		Params:          []Param{p("url", "string", true, "", "短视频分享链接或分享文案")},
		BodyExample:     "url=https://v.douyin.com/xxxxxx/",
		ResponseExample: "{\n  \"code\": 200,\n  \"msg\": \"解析成功\",\n  \"data\": {\n    \"type\": \"video\",\n    \"title\": \"示例视频\",\n    \"cover\": \"https://...\",\n    \"url\": \"https://...\",\n    \"video_backup\": [{\"label\": \"1280P(线路二)\", \"url\": \"https://...\"}],\n    \"extra\": {\"source\": \"istero\"}\n  }\n}",
		PricingMode:     "free", Price: 0.0, PriceUnit: "次",
		RequiresLogin: false, Status: "online", LatencyMs: 0, Popularity: 0,
		Tags: []string{"去水印", "起零数据"}, Sort: 17,
		IsLocal: true,
	}
}

// istPagesSeed 起零数据 10 个适配页的接口定义。api 包的 istpages.go 是行为实现（路由/转发），
// 这里是能力目录里的展示定义，两边用同一组 slug。
func istPagesSeed() []Interface {
	return []Interface{
		{Slug: "baidutop", Name: "百度热搜【起零数据】", Category: "data", Method: "GET", Path: "/v1/ist/baidutop",
			Summary:     "百度实时热搜榜，含排名、描述、热度与搜索直达链接",
			Description: "抓取百度实时热搜榜前 50 条，每条带排名、标题、摘要、缩略图、热度值与百度搜索直达链接。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params:      []Param{}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"热榜", "起零数据"}, Sort: 130, IsLocal: true},
		{Slug: "qqnews", Name: "腾讯新闻热点【起零数据】", Category: "data", Method: "GET", Path: "/v1/ist/qqnews",
			Summary:     "腾讯新闻热点榜，含媒体来源、阅读/点赞/评论数与封面",
			Description: "腾讯新闻热点榜前 50 条，每条带标题、摘要、作者媒体（名称/简介/认证）、封面、阅读数、点赞、评论与原文链接。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params:      []Param{}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"热榜", "起零数据"}, Sort: 131, IsLocal: true},
		{Slug: "goldprice", Name: "今日金价【起零数据】", Category: "data", Method: "GET", Path: "/v1/ist/goldprice",
			Summary:     "上金所贵金属行情：黄金延期、AU9999、沪铂等实时价格与涨跌幅",
			Description: "上海黄金交易所主要品种的实时行情：现价、涨跌幅、最高/最低/开盘/昨收，含黄金延期、迷你黄金延期、AU9999、沪金95、沪铂95 等。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params:      []Param{}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"行情", "起零数据"}, Sort: 132, IsLocal: true},
		{Slug: "doubanmovie", Name: "豆瓣新片榜【起零数据】", Category: "data", Method: "GET", Path: "/v1/ist/doubanmovie",
			Summary:     "豆瓣近期口碑榜：评分、人数、年份/类型/导演主演一句话副标题",
			Description: "豆瓣最近热门电影口碑榜，每部带评分（星级/分值/评价人数）、一句话副标题（年份/地区/类型/导演/主演）与条目页链接，新片有标记。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params:      []Param{}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"影视", "起零数据"}, Sort: 133, IsLocal: true},
		{Slug: "epicfree", Name: "Epic 免费游戏【起零数据】", Category: "tool", Method: "GET", Path: "/v1/ist/epicfree",
			Summary:     "Epic 每周限免游戏清单：标题、描述、宣传图与上架时间",
			Description: "Epic 商城当前限免与即将免费的游戏：标题、描述、宣传图（不同尺寸）、发布/结束时间，lang 可选 cn/en。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params:      []Param{p("lang", "string", false, "cn", "语言：cn 中文（默认）/ en 英文")}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"游戏", "起零数据"}, Sort: 134, IsLocal: true},
		{Slug: "holiday", Name: "节假日查询【起零数据】", Category: "tool", Method: "GET", Path: "/v1/ist/holiday",
			Summary:     "按年查询法定节假日与调休安排（2014-2027）",
			Description: "查询指定年份的法定节假日名称与放假/调休时间列表，不填年份默认查当年。2014-2027 年可用。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params:      []Param{p("year", "int", false, "当年", "年份，2014-2027，默认当年")}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"生活", "起零数据"}, Sort: 135, IsLocal: true},
		{Slug: "kuaidi", Name: "快递追踪【起零数据】", Category: "tool", Method: "GET", Path: "/v1/ist/kuaidi",
			Summary:     "快递物流轨迹查询：揽收/运输/派送/签收全程时间线",
			Description: "输入快递公司编码与单号，返回物流状态（运输中/已揽收/疑难件/已签收/已退签/派件中/清关中/已拒签）与逐条轨迹（时间+内容）。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params:      []Param{p("com", "string", true, "", "快递公司编码，如 zhongtong、yunda、debang、yuantong、shunfeng"), p("num", "string", true, "", "快递单号")}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"生活", "起零数据"}, Sort: 136, IsLocal: true},
		{Slug: "foodcal", Name: "食物卡路里【起零数据】", Category: "tool", Method: "GET", Path: "/v1/ist/foodcal",
			Summary:     "查询食物热量（每 100g），支持模糊搜索与翻页",
			Description: "按食物名称模糊搜索热量数据，返回每 100g 卡路里，支持分页浏览。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params:      []Param{p("food", "string", true, "", "食物名称，如 榴莲"), p("page", "int", false, "1", "页数，默认第 1 页")}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"健康", "起零数据"}, Sort: 137, IsLocal: true},
		{Slug: "qrcode", Name: "二维码生成【起零数据】", Category: "tool", Method: "GET", Path: "/v1/ist/qrcode",
			Summary:     "把链接或文本生成二维码图片，直接在页面里展示与保存",
			Description: "输入任意文本或链接，返回 base64 二维码图片，页面内直接预览。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params:      []Param{p("text", "string", true, "", "要生成二维码的内容：链接、文本均可")}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"工具", "起零数据"}, Sort: 138, IsLocal: true},
		{Slug: "fxrate", Name: "汇率换算【起零数据】", Category: "tool", Method: "GET", Path: "/v1/ist/fxrate",
			Summary:     "实时汇率换算：输入金额与两种币种，双向结果一起给",
			Description: "输入金额、原始币种与目标币种，返回兑换结果与 A⇄B 双向快捷提示及汇率更新时间。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params:      []Param{p("price", "float", true, "", "金额，如 500"), p("form", "string", true, "", "原始币种代码，如 USD"), p("to", "string", true, "", "目标币种代码，如 CNY")}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"金融", "起零数据"}, Sort: 139, IsLocal: true},
		// ---- 第二批 20 个 ----
		{Slug: "dyhot", Name: "抖音热点榜【起零数据】", Category: "data", Method: "GET", Path: "/v1/ist/dyhot",
			Summary: "抖音实时热点榜：排名、热度值与搜索直达链接", Description: "抖音实时热点前 50 条，带热度值与抖音搜索直达链接。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"热榜", "起零数据"}, Sort: 140, IsLocal: true},
		{Slug: "bilihot", Name: "B站热搜榜【起零数据】", Category: "data", Method: "GET", Path: "/v1/ist/bilihot",
			Summary: "B站搜索热榜：当前最热的搜索词与直达链接", Description: "bilibili 搜索热榜前 50 条，带排名与搜索直达链接。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"热榜", "起零数据"}, Sort: 141, IsLocal: true},
		{Slug: "kshot", Name: "快手热榜【起零数据】", Category: "data", Method: "GET", Path: "/v1/ist/kshot",
			Summary: "快手实时热榜：带封面与热度", Description: "快手实时热点前 50 条，带封面缩略图。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"热榜", "起零数据"}, Sort: 142, IsLocal: true},
		{Slug: "tiebahot", Name: "贴吧热议【起零数据】", Category: "data", Method: "GET", Path: "/v1/ist/tiebahot",
			Summary: "百度贴吧热议榜：话题、摘要与讨论数", Description: "贴吧热议话题，带摘要、封面与讨论人数。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"热榜", "起零数据"}, Sort: 143, IsLocal: true},
		{Slug: "sohot", Name: "360热搜【起零数据】", Category: "data", Method: "GET", Path: "/v1/ist/sohot",
			Summary: "360 搜索实时热点：标题、摘要、热度", Description: "360 搜索实时热点榜前 50 条。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"热榜", "起零数据"}, Sort: 144, IsLocal: true},
		{Slug: "wynews", Name: "网易新闻热点【起零数据】", Category: "data", Method: "GET", Path: "/v1/ist/wynews",
			Summary: "网易新闻热点：标题、来源媒体、发布时间与配图", Description: "网易新闻热点榜，带来源媒体、发布时间、配图与原文链接。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"资讯", "起零数据"}, Sort: 145, IsLocal: true},
		{Slug: "weather", Name: "天气查询【起零数据】", Category: "tool", Method: "GET", Path: "/v1/ist/weather",
			Summary: "和风天气实时天气：温度/体感/风力/湿度/降水", Description: "输入城市名，返回和风天气实时观测：温度、体感、天气现象、风向风速、湿度、降水量等。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{p("city", "string", true, "", "城市名称，如 长沙")}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"生活", "起零数据"}, Sort: 146, IsLocal: true},
		{Slug: "oilprice", Name: "今日油价【起零数据】", Category: "tool", Method: "GET", Path: "/v1/ist/oilprice",
			Summary: "按省份/城市查 92/95/98/0 号柴油实时油价与涨幅", Description: "输入省份或城市名，返回当地 92/95/98 号汽油与 0 号柴油价格及较上次调价涨幅。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{p("keyword", "string", true, "", "省份或城市名称，如 成都")}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"生活", "起零数据"}, Sort: 147, IsLocal: true},
		{Slug: "boxoffice", Name: "全球票房榜【起零数据】", Category: "data", Method: "GET", Path: "/v1/ist/boxoffice",
			Summary: "全球影史票房总榜：票房、上映年份", Description: "全球影史票房排名前 50，票房单位为亿美元。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"影视", "起零数据"}, Sort: 148, IsLocal: true},
		{Slug: "steamfree", Name: "Steam喜加一【起零数据】", Category: "tool", Method: "GET", Path: "/v1/ist/steamfree",
			Summary: "Steam 限免情报：标题、简介与领取教程链接", Description: "IT之家整理的 Steam 限免（喜加一）资讯列表，带封面与原文链接。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"游戏", "起零数据"}, Sort: 149, IsLocal: true},
		{Slug: "quake", Name: "地震查询【起零数据】", Category: "data", Method: "GET", Path: "/v1/ist/quake",
			Summary: "历史地震记录：按震级/时间段筛选，带经纬度与地点", Description: "查询历史地震记录，可按最低震级与时间段筛选，返回震级、时间、经纬度、深度与发生地点，支持分页。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{p("m", "string", false, "", "最低震级，如 3.1"), p("startTime", "string", true, "", "开始日期，如 2024-01-01"), p("endTime", "string", false, "", "结束日期"), p("page", "int", false, "1", "页数")}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"数据", "起零数据"}, Sort: 150, IsLocal: true},
		{Slug: "steamstats", Name: "Steam在线人数【起零数据】", Category: "data", Method: "GET", Path: "/v1/ist/steamstats",
			Summary: "Steam 当前/今日峰值在线人数与 24h 走势", Description: "Steam 平台当前在线、今日最低/最高在线与近 24 小时逐半小时走势。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"游戏", "起零数据"}, Sort: 151, IsLocal: true},
		{Slug: "md5", Name: "MD5加密【起零数据】", Category: "tool", Method: "GET", Path: "/v1/ist/md5",
			Summary: "把任意文本转成 MD5 摘要", Description: "输入任意文本，返回 32 位小写 MD5 摘要。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{p("text", "string", true, "", "要加密的内容")}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"开发", "起零数据"}, Sort: 152, IsLocal: true},
		{Slug: "sslcert", Name: "SSL证书检查【起零数据】", Category: "tool", Method: "GET", Path: "/v1/ist/sslcert",
			Summary: "查域名 HTTPS 证书：签发者、有效期、主体信息", Description: "输入域名，返回 SSL 证书序列号、签发时间、到期时间与主体（国家/省/组织/CN）信息。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{p("domain", "string", true, "", "域名，如 baidu.com")}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"开发", "起零数据"}, Sort: 153, IsLocal: true},
		{Slug: "whois", Name: "Whois查询【起零数据】", Category: "tool", Method: "GET", Path: "/v1/ist/whois",
			Summary: "查域名 Whois：注册商、注册/到期时间、状态", Description: "输入顶级域名，返回注册商、注册日期、到期日期、域名状态与注册人邮箱等公开信息。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{p("domain", "string", true, "", "顶级域名，如 baidu.com")}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"开发", "起零数据"}, Sort: 154, IsLocal: true},
		{Slug: "domaincheck", Name: "域名注册查询【起零数据】", Category: "tool", Method: "GET", Path: "/v1/ist/domaincheck",
			Summary: "查域名是否可注册、是否溢价、价格与备案支持", Description: "输入域名查询注册状态：是否已被注册、是否溢价域名、注册/续费价格、是否支持备案。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{p("domain", "string", true, "", "域名，如 baidu.com")}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"开发", "起零数据"}, Sort: 155, IsLocal: true},
		{Slug: "ipquery", Name: "IP归属地【起零数据】", Category: "tool", Method: "GET", Path: "/v1/ist/ipquery",
			Summary: "查 IP 归属：省市区 + 经纬度", Description: "输入 IPv4 地址，返回省/市/区、行政区划代码与经纬度。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{p("ip", "string", true, "", "IPv4 地址")}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"开发", "起零数据"}, Sort: 156, IsLocal: true},
		{Slug: "university", Name: "高校查询【起零数据】", Category: "tool", Method: "GET", Path: "/v1/ist/university",
			Summary: "全国高校库：按名称/城市搜，带 985/211/双一流标记", Description: "按高校名称或所在地模糊搜索全国高校，返回办学性质、类型、是否 985/211/双一流等信息，支持分页。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{p("name", "string", false, "", "高校名称或所在地，如 杭州"), p("page", "int", false, "1", "页数")}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"教育", "起零数据"}, Sort: 157, IsLocal: true},
		{Slug: "drivingexam", Name: "驾考题库【起零数据】", Category: "tool", Method: "GET", Path: "/v1/ist/drivingexam",
			Summary: "科目一/四题库：按关键词搜题，带选项与答案", Description: "按关键词搜索驾考题目（科目一/科目四），返回题干、四个选项与正确答案，支持分页刷题。\n\n数据来自上游「起零数据」(api.istero.com)，消耗其每日额度。",
			Params: []Param{p("keyword", "string", true, "", "题干关键词"), p("page", "int", false, "1", "页数")}, PricingMode: "free", PriceUnit: "次", Status: "online", Tags: []string{"教育", "起零数据"}, Sort: 158, IsLocal: true},
	}
}

// seedLocalInterfaces 老库升级补种：只补缺失的本地能力，不覆盖已有配置
func (s *Store) seedLocalInterfaces() error {
	local := []Interface{dyzzInterface(), xhsjxInterface(), istXhsInterface(), istVideoInterface()}
	local = append(local, istPagesSeed()...)
	for _, it := range local {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(1) FROM interfaces WHERE slug = ?`, it.Slug).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			// 老库已有这条本地能力时，补上「不参与上游同步」标记。
			if _, err := s.db.Exec(`UPDATE interfaces SET is_local = 1 WHERE slug = ?`, it.Slug); err != nil {
				return err
			}
			continue
		}
		if _, err := s.SaveInterface(it); err != nil {
			return err
		}
	}
	return nil
}
