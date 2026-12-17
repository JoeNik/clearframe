package store

import "time"

// Param 描述一个请求参数
type Param struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
	Default  string `json:"default"`
	Desc     string `json:"desc"`
}

// Category 接口分类
type Category struct {
	ID   int64  `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
	Icon string `json:"icon"`
	Sort int    `json:"sort"`
}

// Interface 对外提供的接口
type Interface struct {
	ID                int64     `json:"id"`
	Slug              string    `json:"slug"`
	Name              string    `json:"name"`
	Category          string    `json:"category"`
	Method            string    `json:"method"`
	Path              string    `json:"path"`
	UpstreamPath      string    `json:"upstreamPath"`   // 转发到上游的路径，留空则与 Path 相同
	UpstreamMethod    string    `json:"upstreamMethod"` // 转发到上游的方法，留空则与 Method 相同
	Summary           string    `json:"summary"`
	Description       string    `json:"description"`
	Params            []Param   `json:"params"`
	BodyExample       string    `json:"bodyExample"`
	ResponseExample   string    `json:"responseExample"`
	PricingMode       string    `json:"pricingMode"` // free | paid
	Price             float64   `json:"price"`
	PriceUnit         string    `json:"priceUnit"`
	UpstreamPricing   string    `json:"upstreamPricing"`   // 上游计费状态快照: free | paid | ''（未同步）
	UpstreamPrice     float64   `json:"upstreamPrice"`     // 上游标价
	UpstreamPriceUnit string    `json:"upstreamPriceUnit"` // 上游计价单位
	FreeQuota         int       `json:"freeQuota"`
	RequiresLogin     bool      `json:"requiresLogin"`
	Status            string    `json:"status"` // online | offline | maintenance
	LatencyMs         int       `json:"latencyMs"`
	Popularity        int       `json:"popularity"`
	Tags              []string  `json:"tags"`
	Sort              int       `json:"sort"`
	FirstSeenAt       time.Time `json:"firstSeenAt"`
	Adapted           bool      `json:"adapted"`     // 管理员确认已完成本站适配
	AutoOffline       bool      `json:"autoOffline"` // 因上游转收费而自动下线
	IsLocal           bool      `json:"isLocal"`     // 本站本地能力，不参与上游同步与下架处理
	IsNew             bool      `json:"isNew"`       // 首次发现未满 14 天
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

// APIKey 用户调用本站网关用的密钥
type APIKey struct {
	ID         int64      `json:"id"`
	UserID     int64      `json:"userId"`
	Username   string     `json:"username"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"` // sk-xxxx 前 10 位，用于展示
	Status     string     `json:"status"` // active | disabled
	Quota      int        `json:"quota"`  // 每日调用上限，0 表示不限
	UsedToday  int        `json:"usedToday"`
	UsedTotal  int64      `json:"usedTotal"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	CreatedAt  time.Time  `json:"createdAt"`
}

// Usage 网关调用记录
type Usage struct {
	ID       int64     `json:"id"`
	KeyID    int64     `json:"keyId"`
	UserID   int64     `json:"userId"`
	Username string    `json:"username"`
	Slug     string    `json:"slug"`
	Path     string    `json:"path"`
	Method   string    `json:"method"`
	Status   int       `json:"status"`
	Ms       int64     `json:"ms"`
	IP       string    `json:"ip"`
	Stream   bool      `json:"stream"`
	TS       time.Time `json:"ts"`
}

// User 后台/前台账号
type User struct {
	ID             int64      `json:"id"`
	Username       string     `json:"username"`
	Email          string     `json:"email"`
	Role           string     `json:"role"` // admin | user
	Status         string     `json:"status"`
	CreatedAt      time.Time  `json:"createdAt"`
	LastLogin      *time.Time `json:"lastLogin"`
	Note           string     `json:"note"`
	MustChangePass bool       `json:"mustChangePass"` // 使用默认密码，登录后强制修改
}

// Voice 克隆音色
type Voice struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Owner       string `json:"-"` // 归属账号只在服务端使用，不返回给任何前端
	Mime        string `json:"mime"`
	Size        int64  `json:"size"`
	DurationMs  int    `json:"durationMs"`
	Source      string `json:"source"` // upload | record | design
	Note        string `json:"note"`
	FishModelID string `json:"fishModelId,omitempty"` // FishAudio 持久克隆模型 ID（首次用 Fish 合成时创建）
	Published   bool   `json:"published"`             // 管理员发布后全站可用
	// Langs 支持的语言标签（zh / zh-TW / nan 等），保存时勾选、管理端可改。
	// 标注 nan 的音色在前台出现「转繁体朗读」开关。
	Langs     []string  `json:"langs,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	HasAudio  bool      `json:"hasAudio"`
}

// Render 合成记录
type Render struct {
	ID         int64     `json:"id"`
	Owner      string    `json:"owner"`
	VoiceID    int64     `json:"voiceId"`
	VoiceName  string    `json:"voiceName"`
	Model      string    `json:"model"`
	Text       string    `json:"text"`
	Style      string    `json:"style"`
	Format     string    `json:"format"`
	Size       int64     `json:"size"`
	DurationMs int       `json:"durationMs"`
	CreatedAt  time.Time `json:"createdAt"`
	// CacheKey 是本次合成的条件指纹，只在服务端用于复用，不返回前台。
	CacheKey string `json:"-"`
	// Enhance / Traditional 记录这条音频实际是否使用了 AI 情感标签、台语化朗读。
	Enhance     bool `json:"enhance"`
	Traditional bool `json:"traditional"`
	// SegmentIndex / SegmentTotal 记录批量合成中的分段位置（1 起）。
	// 单独生成时为 0/0，前台据此显示「分段(1/3)」并便于在记录里区分。
	SegmentIndex int `json:"segmentIndex,omitempty"`
	SegmentTotal int `json:"segmentTotal,omitempty"`
}

// AdSlot 广告位
type AdSlot struct {
	Slot    string `json:"slot"`
	Name    string `json:"name"`
	HTML    string `json:"html"`
	Enabled bool   `json:"enabled"`
}

// LogEntry 访问日志
type LogEntry struct {
	ID       int64     `json:"id"`
	TS       time.Time `json:"ts"`
	IP       string    `json:"ip"`
	Method   string    `json:"method"`
	Path     string    `json:"path"`
	Status   int       `json:"status"`
	Ms       int64     `json:"ms"`
	Kind     string    `json:"kind"`
	UA       string    `json:"ua"`
	UserID   int64     `json:"userId"`
	Username string    `json:"username"`
	Action   string    `json:"action"`
	Slug     string    `json:"slug"`
	Target   string    `json:"target"`
	// Req / Resp 是脱敏、截断后的请求与响应摘要，供后台排查问题。
	Req  string `json:"req"`
	Resp string `json:"resp"`
}

// FishVoicePreset FishAudio 预置音色（公共音色库里的模型）
type FishVoicePreset struct {
	Name  string `json:"name"`
	RefID string `json:"refId"` // FishAudio 模型 ID，空表示 FishAudio 默认音色
	// Desc 音色介绍，拉取/手动添加时自动从 FishAudio 官网同步。
	Desc string `json:"desc,omitempty"`
	// Hidden 隐藏后不在前台音色目录出现，后台仍可管理。
	Hidden bool `json:"hidden,omitempty"`
	// Langs 该音色支持的语言标签（zh / zh-TW / nan 等）。
	// 标注 nan（闽南语/台语）的音色，前台出现「转繁体朗读」开关：
	// 闽南语模型对繁体文本发音更准。
	Langs []string `json:"langs,omitempty"`
}

// FishTTSConfig FishAudio 供应商配置
type FishTTSConfig struct {
	Enabled      bool              `json:"enabled"`
	BaseURL      string            `json:"baseUrl"`
	APIKey       string            `json:"apiKey"`
	Models       []string          `json:"models"`       // 后台配置、前端可选的 TTS 模型
	DefaultModel string            `json:"defaultModel"` // 默认模型
	Presets      []FishVoicePreset `json:"presets"`      // 后台配置的预置音色
	// TaiwaneseLLM 开启后，「台语化朗读」会在内置台语词典之上，再调用已配置的
	// AI 供应商按台语口语改写一遍；AI 失败时自动回落到词典结果。
	TaiwaneseLLM bool `json:"taiwaneseLLM"`
}

// TTSAIProvider 一个第三方 AI 供应商配置。后台可保存多个，选其中一个启用。
type TTSAIProvider struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Format      string  `json:"format"` // openai_chat | openai_responses | anthropic_messages
	BaseURL     string  `json:"baseUrl"`
	APIKey      string  `json:"apiKey"`
	Model       string  `json:"model"`
	TimeoutSec  int     `json:"timeoutSec"`
	MaxTokens   int     `json:"maxTokens"`
	Temperature float64 `json:"temperature"`
}

// TTSEnhanceConfig 第三方 AI 标签增强配置。
// 文本先经 AI 插入情绪/停顿标签，再交给 FishAudio 或 MiMo 合成。
type TTSEnhanceConfig struct {
	Enabled      bool            `json:"enabled"`
	RequireLogin bool            `json:"requireLogin"`
	FishEnabled  bool            `json:"fishEnabled"`
	MimoEnabled  bool            `json:"mimoEnabled"`
	Providers    []TTSAIProvider `json:"providers"`
	// ActiveProvider 是当前启用的供应商 ID；同一时间只启用一个。
	ActiveProvider string `json:"activeProvider"`
	FishPrompt     string `json:"fishPrompt"`
	MimoPrompt     string `json:"mimoPrompt"`

	// 旧版单供应商字段，仅用于读取旧配置后迁移到 Providers。
	LegacyFormat      string  `json:"format,omitempty"`
	LegacyBaseURL     string  `json:"baseUrl,omitempty"`
	LegacyAPIKey      string  `json:"apiKey,omitempty"`
	LegacyModel       string  `json:"model,omitempty"`
	LegacyTimeoutSec  int     `json:"timeoutSec,omitempty"`
	LegacyMaxTokens   int     `json:"maxTokens,omitempty"`
	LegacyTemperature float64 `json:"temperature,omitempty"`
}

// TTSConfig 音色工坊配置（MiMo 与 FishAudio 双供应商）
type TTSConfig struct {
	Enabled       bool   `json:"enabled"`
	Provider      string `json:"provider"` // 默认供应商：mimo | fish
	MimoEnabled   bool   `json:"mimoEnabled"`
	BaseURL       string `json:"baseUrl"`
	APIKey        string `json:"apiKey"`
	Model         string `json:"model"`
	DesignModel   string `json:"designModel"`
	PresetModel   string `json:"presetModel"`
	DefaultVoice  string `json:"defaultVoice"`
	MaxUploadMB   int    `json:"maxUploadMb"`
	MaxVideoMB    int    `json:"maxVideoMb"`
	MaxChars      int    `json:"maxChars"`
	TimeoutSec    int    `json:"timeoutSec"`
	GuestAllowed  bool   `json:"guestAllowed"`
	KeepRenderDay int    `json:"keepRenderDays"`
	// VoiceKeepDay 音色样本保留天数；0 表示不自动删除。
	// 只清理超过期限、未发布且没有合成记录引用的音色，避免误删正在使用的音色。
	VoiceKeepDay int              `json:"voiceKeepDays"`
	Fish         FishTTSConfig    `json:"fish"`
	Enhance      TTSEnhanceConfig `json:"enhance"`
}

// Settings 全站配置
type Settings struct {
	SiteName        string `json:"siteName"`
	SiteTagline     string `json:"siteTagline"`
	SiteDesc        string `json:"siteDesc"`
	LogoText        string `json:"logoText"`
	ICP             string `json:"icp"`
	FooterText      string `json:"footerText"`
	Announcement    string `json:"announcement"`
	ShowAnnounce    bool   `json:"showAnnouncement"`
	UpstreamBase    string `json:"upstreamBase"`
	UpstreamPrefix  string `json:"upstreamPrefix"`
	UpstreamKey     string `json:"upstreamKey"`
	UpstreamAuthHdr string `json:"upstreamAuthHeader"`
	UpstreamAuthPfx string `json:"upstreamAuthPrefix"`
	// 抖音数据服务（旁挂 Douyin_TikTok_Download_API）：
	// 「抖音作者作品分析」不走上游转发，由本站直连这个旁挂服务翻页聚合
	DouyinSidecar    string `json:"douyinSidecar"`
	DouyinSidecarKey string `json:"douyinSidecarKey"`
	// 小红书登录 Cookie：笔记页未登录会 302 到 /login，「小红书无水印解析」需带登录态请求（建议用小号）
	XhsCookie string `json:"xhsCookie"`
	// 起零数据（api.istero.com）接入：Token 在其开发者中心获取；每日额度按注册套餐填写，0 表示不限。
	// 支持多个 Token（换行分隔，对应注册的多个账号），额度耗尽自动换下一个；旧字段 IstToken 兼容保留。
	IstTokens     string `json:"istTokens"`
	IstToken      string `json:"istToken"`
	IstDailyQuota int    `json:"istDailyQuota"`
	// 登录会话有效期（小时）：作用于 Cookie MaxAge 与会话过期时间，改后对新登录生效
	SessionTTLHours int `json:"sessionTtlHours"`
	// 行为日志保留天数：0 表示不按时间清理（仍受 5 万条上限约束）
	LogKeepDay int `json:"logKeepDays"`
	// 邮件服务（SMTP）：找回密码与邮箱绑定的验证码发信通道
	SMTPHost        string   `json:"smtpHost"`
	SMTPPort        int      `json:"smtpPort"`
	SMTPUser        string   `json:"smtpUser"`
	SMTPPass        string   `json:"smtpPass"`
	SMTPFrom        string   `json:"smtpFrom"`
	SMTPTLS         string   `json:"smtpTls"` // ssl(465) | starttls(587) | none
	GatewayEnabled  bool     `json:"gatewayEnabled"`
	PublicBase      string   `json:"publicBase"`
	DefaultQuota    int      `json:"defaultQuota"`
	GuestDailyQuota int      `json:"guestDailyQuota"`
	PlaygroundKey   string   `json:"playgroundKey"`
	AllowGuest      bool     `json:"allowGuest"`
	AllowPlayground bool     `json:"allowPlayground"`
	RequireLoginAll bool     `json:"requireLoginAll"`
	RegisterOpen    bool     `json:"registerOpen"`
	Maintenance     bool     `json:"maintenance"`
	MaintenanceMsg  string   `json:"maintenanceMsg"`
	ShowStats       bool     `json:"showStats"`
	RateLimitPerMin int      `json:"rateLimitPerMin"`
	RateLimitBurst  int      `json:"rateLimitBurst"`
	MaxBodyMB       int      `json:"maxBodyMb"`
	BanMinutes      int      `json:"banMinutes"`
	AdminIPAllow    []string `json:"adminIpAllow"`
	// 前台功能开关
	CapabilitiesEnabled bool `json:"capabilitiesEnabled"`
	AuthorsEnabled      bool `json:"authorsEnabled"`
	// 站内两套数据源的平行总开关：缺省视为开启（后加字段，见 loadSettings 的兼容处理）。
	// IstEnabled 控制起零数据（api.istero.com）的全部能力；UpstreamEnabled 控制所有
	// 非本地能力的外部上游转发。关闭后对应能力在前台目录/详情/调用中整体下线。
	IstEnabled      bool `json:"istEnabled"`
	UpstreamEnabled bool `json:"upstreamEnabled"`
	// 上游接口定时同步（管理员可关闭；默认每 6 小时）
	UpstreamSyncEnabled     bool      `json:"upstreamSyncEnabled"`
	UpstreamSyncIntervalMin int       `json:"upstreamSyncIntervalMin"`
	UpstreamLastSyncAt      int64     `json:"upstreamLastSyncAt"` // Unix 秒，最近一次尝试
	UpstreamLastSyncCount   int       `json:"upstreamLastSyncCount"`
	UpstreamLastSyncError   string    `json:"upstreamLastSyncError"`
	UpstreamLastSyncMessage string    `json:"upstreamLastSyncMessage"`
	TTS                     TTSConfig `json:"tts"`
}

// Clone 深拷贝配置里的切片，返回与 Store 内部状态互不共享的副本。
// Settings() 只是值拷贝，切片仍与内存里的配置共享底层数组；encoding/json
// 解码到已有切片时会复用这块数组，可能连带改写旧值（例如保存时提交的脱敏
// Key 覆盖掉 old 里的真实 Key，preserveSecrets 就保留不了原值）。
func (s Settings) Clone() Settings {
	c := s
	if s.AdminIPAllow != nil {
		c.AdminIPAllow = append([]string(nil), s.AdminIPAllow...)
	}
	if s.TTS.Fish.Models != nil {
		c.TTS.Fish.Models = append([]string(nil), s.TTS.Fish.Models...)
	}
	if s.TTS.Fish.Presets != nil {
		c.TTS.Fish.Presets = make([]FishVoicePreset, len(s.TTS.Fish.Presets))
		for i, p := range s.TTS.Fish.Presets {
			if p.Langs != nil {
				p.Langs = append([]string(nil), p.Langs...)
			}
			c.TTS.Fish.Presets[i] = p
		}
	}
	if s.TTS.Enhance.Providers != nil {
		c.TTS.Enhance.Providers = append([]TTSAIProvider(nil), s.TTS.Enhance.Providers...)
	}
	return c
}

// DefaultSettings 返回出厂配置
func DefaultSettings() Settings {
	return Settings{
		SiteName:                "清影 ClearFrame",
		SiteTagline:             "粘贴链接，原画直出",
		SiteDesc:                "粘贴分享链接，自动识别平台并解析出无水印原画视频、图集与实况照片，支持抖音、快手、B站、视频号等 30+ 站点。",
		LogoText:                "清",
		FooterText:              "© 2026 清影 ClearFrame · 仅供个人学习与研究使用",
		Announcement:            "已接入短视频解析聚合通道，覆盖 30+ 平台；部分能力来自第三方平台，仅供学习研究，请勿用于商业用途。",
		ShowAnnounce:            true,
		UpstreamBase:            "", // 部署后在后台「全局设置 → 上游接入」填写，不内置具体上游地址
		UpstreamPrefix:          "/api",
		UpstreamAuthHdr:         "x-api-key",
		UpstreamAuthPfx:         "",
		GatewayEnabled:          true,
		DefaultQuota:            1000,
		GuestDailyQuota:         20,
		AllowGuest:              true,
		AllowPlayground:         true,
		RegisterOpen:            true,
		ShowStats:               true,
		RateLimitPerMin:         120,
		RateLimitBurst:          40,
		MaxBodyMB:               4,
		BanMinutes:              15,
		SessionTTLHours:         720, // 登录会话默认 30 天
		LogKeepDay:              30,
		CapabilitiesEnabled:     true,
		AuthorsEnabled:          true,
		IstEnabled:              true,
		UpstreamEnabled:         true,
		UpstreamSyncEnabled:     true,
		UpstreamSyncIntervalMin: 360,
		SMTPPort:                465,
		SMTPTLS:                 "ssl",
		MaintenanceMsg:          "服务升级中，预计 10 分钟后恢复。",
		TTS: TTSConfig{
			Enabled:       true,
			Provider:      "mimo",
			MimoEnabled:   true,
			BaseURL:       "https://api.xiaomimimo.com/v1",
			Model:         "mimo-v2.5-tts-voiceclone",
			DesignModel:   "mimo-v2.5-tts-voicedesign",
			PresetModel:   "mimo-v2.5-tts",
			DefaultVoice:  "冰糖",
			MaxUploadMB:   2,
			MaxVideoMB:    50,
			MaxChars:      2000,
			TimeoutSec:    90,
			GuestAllowed:  true,
			KeepRenderDay: 30,
			VoiceKeepDay:  0, // 默认不自动删除音色样本，由管理员显式开启
			Fish: FishTTSConfig{
				Enabled:      false,
				BaseURL:      "https://api.fish.audio",
				Models:       []string{"s3-pro", "s3-pro-free", "s2.1-pro", "s2.1-pro-free", "s2-pro"},
				DefaultModel: "s3-pro",
				Presets:      []FishVoicePreset{},
			},
			Enhance: TTSEnhanceConfig{
				Enabled:      false,
				RequireLogin: true,
				FishEnabled:  true,
				MimoEnabled:  true,
				FishPrompt:   DefaultFishEnhancePrompt,
				MimoPrompt:   DefaultMimoEnhancePrompt,
			},
		},
	}
}
