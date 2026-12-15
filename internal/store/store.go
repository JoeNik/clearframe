package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// Store 封装 SQLite 访问
type Store struct {
	db       *sql.DB
	mu       sync.RWMutex
	settings Settings

	blockMu    sync.RWMutex
	blockCache *blockCache
}

// Open 打开（或创建）数据库并执行迁移
func Open(path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("创建数据目录失败: %w", err)
		}
	}
	dsn := path + "?_pragma=busy_timeout(8000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// SQLite 单写者，连接数不宜过大
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(time.Hour)
	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("连接数据库失败: %w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		return nil, err
	}
	if err := s.loadSettings(); err != nil {
		return nil, err
	}
	if err := s.seed(); err != nil {
		return nil, err
	}
	if err := s.reloadBlocklist(); err != nil {
		return nil, fmt.Errorf("加载黑名单失败: %w", err)
	}
	return s, nil
}

// DB 暴露底层连接（供少数场景使用）
func (s *Store) DB() *sql.DB { return s.db }

// Close 关闭数据库
func (s *Store) Close() error { return s.db.Close() }

const schema = `
CREATE TABLE IF NOT EXISTS categories (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  slug TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  icon TEXT NOT NULL DEFAULT '',
  sort INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS interfaces (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  slug TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  category TEXT NOT NULL DEFAULT '',
  method TEXT NOT NULL DEFAULT 'POST',
  path TEXT NOT NULL DEFAULT '',
  upstream_path TEXT NOT NULL DEFAULT '',
  upstream_method TEXT NOT NULL DEFAULT '',
  summary TEXT NOT NULL DEFAULT '',
  description TEXT NOT NULL DEFAULT '',
  params TEXT NOT NULL DEFAULT '[]',
  body_example TEXT NOT NULL DEFAULT '',
  response_example TEXT NOT NULL DEFAULT '',
  pricing_mode TEXT NOT NULL DEFAULT 'free',
  price REAL NOT NULL DEFAULT 0,
  price_unit TEXT NOT NULL DEFAULT '次',
  free_quota INTEGER NOT NULL DEFAULT 0,
  requires_login INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL DEFAULT 'online',
  latency_ms INTEGER NOT NULL DEFAULT 0,
  popularity INTEGER NOT NULL DEFAULT 0,
  tags TEXT NOT NULL DEFAULT '',
  sort INTEGER NOT NULL DEFAULT 0,
  first_seen_at INTEGER NOT NULL DEFAULT 0,
  adapted INTEGER NOT NULL DEFAULT 1,
  auto_offline INTEGER NOT NULL DEFAULT 0,
  is_local INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_iface_cat ON interfaces(category);
CREATE INDEX IF NOT EXISTS idx_iface_status ON interfaces(status);

CREATE TABLE IF NOT EXISTS settings (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  json TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS users (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  username TEXT NOT NULL UNIQUE,
  pass_hash TEXT NOT NULL,
  role TEXT NOT NULL DEFAULT 'user',
  status TEXT NOT NULL DEFAULT 'active',
  note TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  last_login INTEGER
);

CREATE TABLE IF NOT EXISTS sessions (
  token TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL,
  ip TEXT NOT NULL DEFAULT '',
  ua TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id);

CREATE TABLE IF NOT EXISTS email_codes (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  email TEXT NOT NULL,
  purpose TEXT NOT NULL,
  code TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  used INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_email_codes_email ON email_codes(email, purpose);

CREATE TABLE IF NOT EXISTS voice_demos (
  key TEXT PRIMARY KEY,
  audio BLOB NOT NULL,
  mime TEXT NOT NULL DEFAULT 'audio/wav',
  created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS voices (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  owner TEXT NOT NULL DEFAULT '',
  mime TEXT NOT NULL DEFAULT 'audio/wav',
  size INTEGER NOT NULL DEFAULT 0,
  duration_ms INTEGER NOT NULL DEFAULT 0,
  source TEXT NOT NULL DEFAULT 'upload',
  note TEXT NOT NULL DEFAULT '',
  fish_model_id TEXT NOT NULL DEFAULT '',
  published INTEGER NOT NULL DEFAULT 0,
  audio BLOB,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_voices_owner ON voices(owner);

CREATE TABLE IF NOT EXISTS renders (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  owner TEXT NOT NULL DEFAULT '',
  voice_id INTEGER NOT NULL DEFAULT 0,
  voice_name TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  text TEXT NOT NULL DEFAULT '',
  style TEXT NOT NULL DEFAULT '',
  format TEXT NOT NULL DEFAULT 'wav',
  size INTEGER NOT NULL DEFAULT 0,
  duration_ms INTEGER NOT NULL DEFAULT 0,
  audio BLOB,
  created_at INTEGER NOT NULL,
  cache_key TEXT NOT NULL DEFAULT '',
  enhance INTEGER NOT NULL DEFAULT 0,
  traditional INTEGER NOT NULL DEFAULT 0,
  segment_index INTEGER NOT NULL DEFAULT 0,
  segment_total INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_renders_owner ON renders(owner);

CREATE TABLE IF NOT EXISTS ad_slots (
  slot TEXT PRIMARY KEY,
  name TEXT NOT NULL DEFAULT '',
  html TEXT NOT NULL DEFAULT '',
  enabled INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS logs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ts INTEGER NOT NULL,
  ip TEXT NOT NULL DEFAULT '',
  method TEXT NOT NULL DEFAULT '',
  path TEXT NOT NULL DEFAULT '',
  status INTEGER NOT NULL DEFAULT 0,
  ms INTEGER NOT NULL DEFAULT 0,
  kind TEXT NOT NULL DEFAULT '',
  ua TEXT NOT NULL DEFAULT '',
  user_id INTEGER NOT NULL DEFAULT 0,
  username TEXT NOT NULL DEFAULT '',
  action TEXT NOT NULL DEFAULT '',
  slug TEXT NOT NULL DEFAULT '',
  target TEXT NOT NULL DEFAULT '',
  req TEXT NOT NULL DEFAULT '',
  resp TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_logs_ts ON logs(ts);

-- 用户 / IP 黑名单：kind = ip | user。expires_at = 0 表示永久。
CREATE TABLE IF NOT EXISTS blocklist (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  kind TEXT NOT NULL,
  value TEXT NOT NULL,
  user_id INTEGER NOT NULL DEFAULT 0,
  reason TEXT NOT NULL DEFAULT '',
  expires_at INTEGER NOT NULL DEFAULT 0,
  created_by TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  UNIQUE(kind, value)
);

CREATE TABLE IF NOT EXISTS counters (
  key TEXT PRIMARY KEY,
  val INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS api_keys (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id INTEGER NOT NULL,
  name TEXT NOT NULL DEFAULT '',
  prefix TEXT NOT NULL DEFAULT '',
  hash TEXT NOT NULL UNIQUE,
  status TEXT NOT NULL DEFAULT 'active',
  quota INTEGER NOT NULL DEFAULT 0,
  used_today INTEGER NOT NULL DEFAULT 0,
  used_total INTEGER NOT NULL DEFAULT 0,
  day TEXT NOT NULL DEFAULT '',
  last_used_at INTEGER,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_keys_user ON api_keys(user_id);
CREATE INDEX IF NOT EXISTS idx_keys_hash ON api_keys(hash);

CREATE TABLE IF NOT EXISTS usage (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  key_id INTEGER NOT NULL DEFAULT 0,
  user_id INTEGER NOT NULL DEFAULT 0,
  username TEXT NOT NULL DEFAULT '',
  slug TEXT NOT NULL DEFAULT '',
  path TEXT NOT NULL DEFAULT '',
  method TEXT NOT NULL DEFAULT '',
  status INTEGER NOT NULL DEFAULT 0,
  ms INTEGER NOT NULL DEFAULT 0,
  ip TEXT NOT NULL DEFAULT '',
  stream INTEGER NOT NULL DEFAULT 0,
  ts INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_usage_ts ON usage(ts);
CREATE INDEX IF NOT EXISTS idx_usage_user ON usage(user_id);
CREATE INDEX IF NOT EXISTS idx_usage_key ON usage(key_id);

-- 关注的抖音作者：关注关系按用户隔离
CREATE TABLE IF NOT EXISTS dy_authors (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id INTEGER NOT NULL,
  sec_uid TEXT NOT NULL,
  nickname TEXT NOT NULL DEFAULT '',
  avatar TEXT NOT NULL DEFAULT '',
  signature TEXT NOT NULL DEFAULT '',
  follower_count INTEGER NOT NULL DEFAULT 0,
  aweme_count INTEGER NOT NULL DEFAULT 0,
  last_synced_at INTEGER NOT NULL DEFAULT 0,
  last_new_count INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  UNIQUE(user_id, sec_uid)
);
CREATE INDEX IF NOT EXISTS idx_dy_authors_user ON dy_authors(user_id);

-- 作品快照：按作者全局共享（公开数据，谁刷新过其他人直接受益），关注关系删除后数据保留
CREATE TABLE IF NOT EXISTS dy_videos (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  sec_uid TEXT NOT NULL,
  aweme_id TEXT NOT NULL,
  title TEXT NOT NULL DEFAULT '',
  descr TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL DEFAULT 'video',
  url TEXT NOT NULL DEFAULT '',
  cover TEXT NOT NULL DEFAULT '',
  create_time INTEGER NOT NULL DEFAULT 0,
  duration INTEGER NOT NULL DEFAULT 0,
  is_top INTEGER NOT NULL DEFAULT 0,
  is_deleted INTEGER NOT NULL DEFAULT 0,
  is_private INTEGER NOT NULL DEFAULT 0,
  digg_count INTEGER NOT NULL DEFAULT 0,
  comment_count INTEGER NOT NULL DEFAULT 0,
  share_count INTEGER NOT NULL DEFAULT 0,
  collect_count INTEGER NOT NULL DEFAULT 0,
  play_count INTEGER,
  interact_rate REAL,
  stats_updated_at INTEGER NOT NULL DEFAULT 0,
  first_seen_at INTEGER NOT NULL DEFAULT 0,
  last_seen_at INTEGER NOT NULL DEFAULT 0,
  UNIQUE(sec_uid, aweme_id)
);
CREATE INDEX IF NOT EXISTS idx_dy_videos_sec ON dy_videos(sec_uid, create_time DESC);
`

func (s *Store) migrate() error {
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("初始化表结构失败: %w", err)
	}
	// 老库补列（SQLite 不支持 IF NOT EXISTS 加列，忽略重复错误即可）
	for _, col := range []struct{ table, name, def string }{
		{"interfaces", "upstream_path", "TEXT NOT NULL DEFAULT ''"},
		{"interfaces", "upstream_method", "TEXT NOT NULL DEFAULT ''"},
		// 上游计费状态快照：由「从上游同步」写入，与本地计费设置（pricing_mode/price/price_unit）互不干扰
		{"interfaces", "upstream_pricing", "TEXT NOT NULL DEFAULT ''"},
		{"interfaces", "upstream_price", "REAL NOT NULL DEFAULT 0"},
		{"interfaces", "upstream_price_unit", "TEXT NOT NULL DEFAULT ''"},
		// 首次登录强制改密标记：使用内置默认密码的管理员账号为 1
		{"users", "must_change_pass", "INTEGER NOT NULL DEFAULT 0"},
		// 找回密码 / 邮箱绑定依赖的邮箱字段
		{"users", "email", "TEXT NOT NULL DEFAULT ''"},
		// FishAudio 持久克隆模型：首次用 FishAudio 合成时惰性创建
		{"voices", "fish_model_id", "TEXT NOT NULL DEFAULT ''"},
		// 管理员发布的公共克隆音色：发布后所有用户都能在目录里看到
		{"voices", "published", "INTEGER NOT NULL DEFAULT 0"},
		// 音色支持的语言标签（JSON 数组，如 ["zh","nan"]）：
		// 用户保存时勾选、管理端可改；nan（闽南语）音色前台会出现「转繁体朗读」
		{"voices", "langs", "TEXT NOT NULL DEFAULT ''"},
		// 合成记录使用的模型：文件名与记录标题按「音色 + 模型」展示
		{"renders", "model", "TEXT NOT NULL DEFAULT ''"},
		// 合成条件指纹：相同用户、相同文本/音色/模型/增强选项时直接复用音频
		{"renders", "cache_key", "TEXT NOT NULL DEFAULT ''"},
		// 该条音频实际使用的 AI 情感标签与台语化朗读，前台记录列表据此打标
		{"renders", "enhance", "INTEGER NOT NULL DEFAULT 0"},
		{"renders", "traditional", "INTEGER NOT NULL DEFAULT 0"},
		// 上游同步发现的新接口：首次发现时间与管理员适配状态
		{"interfaces", "first_seen_at", "INTEGER NOT NULL DEFAULT 0"},
		{"interfaces", "adapted", "INTEGER NOT NULL DEFAULT 1"},
		// 上游转收费自动下线标记；管理员手动重新上线时清除，避免反复被定时任务下线
		{"interfaces", "auto_offline", "INTEGER NOT NULL DEFAULT 0"},
		// 本站本地能力：不参与上游市场同步，也不会因上游清单缺失被自动下线
		{"interfaces", "is_local", "INTEGER NOT NULL DEFAULT 0"},
		// 行为监控：把请求归到具体用户、动作、能力与目标链接。
		// 老日志没有这些字段，补空值即可，不影响已有记录。
		{"logs", "user_id", "INTEGER NOT NULL DEFAULT 0"},
		{"logs", "username", "TEXT NOT NULL DEFAULT ''"},
		{"logs", "action", "TEXT NOT NULL DEFAULT ''"},
		{"logs", "slug", "TEXT NOT NULL DEFAULT ''"},
		{"logs", "target", "TEXT NOT NULL DEFAULT ''"},
		// 请求/响应摘要：脱敏并截断后存库，行为监控详情里展开查看
		{"logs", "req", "TEXT NOT NULL DEFAULT ''"},
		{"logs", "resp", "TEXT NOT NULL DEFAULT ''"},
		// 批量合成的分段位置：老记录为 0/0，前台不显示分段标签
		{"renders", "segment_index", "INTEGER NOT NULL DEFAULT 0"},
		{"renders", "segment_total", "INTEGER NOT NULL DEFAULT 0"},
	} {
		_, _ = s.db.Exec(`ALTER TABLE ` + col.table + ` ADD COLUMN ` + col.name + ` ` + col.def)
	}
	// 老库没有 first_seen_at：用创建时间补齐，避免全部被误判成新接口
	_, _ = s.db.Exec(`UPDATE interfaces SET first_seen_at = created_at WHERE first_seen_at = 0`)
	_, _ = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_iface_path ON interfaces(path)`)
	_, _ = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_users_email ON users(email)`)
	// 这些索引依赖上面补出的列，必须等 ALTER 完成后再建。
	_, _ = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_logs_user ON logs(user_id)`)
	_, _ = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_logs_ip ON logs(ip)`)
	_, _ = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_logs_action ON logs(action)`)
	_, _ = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_logs_slug ON logs(slug)`)
	_, _ = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_renders_cache ON renders(owner, cache_key)`)
	_, _ = s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_blocklist_kind ON blocklist(kind)`)
	return nil
}

// ---------- settings ----------

func (s *Store) loadSettings() error {
	var raw string
	err := s.db.QueryRow(`SELECT json FROM settings WHERE id = 1`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		s.settings = DefaultSettings()
		return s.persistSettings()
	}
	if err != nil {
		return err
	}
	cfg := DefaultSettings()
	// 1) 修复历史脏键：早期版本把 IstTokens 的 JSON tag 错写成了占位符字符串
	//    （形如 "{{...}}"），Token 值存在这个异常键名下。启动时迁移到 istTokens，
	//    并把清理后的 JSON 立即回写，避免后台保存遇到未知字段整单被拒。
	savedKeys := map[string]json.RawMessage{}
	migrated := false
	if json.Unmarshal([]byte(raw), &savedKeys) == nil {
		for k, v := range savedKeys {
			if strings.HasPrefix(k, "{{") && strings.Contains(k, "SECRET") {
				if _, exists := savedKeys["istTokens"]; !exists {
					savedKeys["istTokens"] = v
				}
				delete(savedKeys, k)
				migrated = true
			}
		}
		if migrated {
			if b, err := json.Marshal(savedKeys); err == nil {
				raw = string(b)
				_, _ = s.db.Exec(`UPDATE settings SET json = ? WHERE id = 1`, raw)
			}
		}
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		// 配置损坏时回落到默认值，避免整个服务起不来
		cfg = DefaultSettings()
	}
	// 2) 后加的布尔开关无法从零值区分「未配置」与「已关闭」：
	//    老配置里没有这些键时按出厂默认（开启）处理，避免升级后能力被整体下线。
	if _, ok := savedKeys["istEnabled"]; !ok {
		cfg.IstEnabled = true
	}
	if _, ok := savedKeys["upstreamEnabled"]; !ok {
		cfg.UpstreamEnabled = true
	}
	// 补齐可能缺失的字段
	def := DefaultSettings()
	if cfg.TTS.MaxUploadMB <= 0 {
		cfg.TTS.MaxUploadMB = def.TTS.MaxUploadMB
	}
	if cfg.TTS.MaxVideoMB <= 0 {
		cfg.TTS.MaxVideoMB = def.TTS.MaxVideoMB
	}
	if cfg.TTS.MaxChars <= 0 {
		cfg.TTS.MaxChars = def.TTS.MaxChars
	}
	if cfg.TTS.TimeoutSec <= 0 {
		cfg.TTS.TimeoutSec = def.TTS.TimeoutSec
	}
	if cfg.TTS.BaseURL == "" {
		cfg.TTS.BaseURL = def.TTS.BaseURL
	}
	if cfg.TTS.Model == "" {
		cfg.TTS.Model = def.TTS.Model
	}
	if cfg.TTS.Provider != "fish" {
		cfg.TTS.Provider = "mimo"
	}
	if cfg.TTS.Fish.BaseURL == "" {
		cfg.TTS.Fish.BaseURL = def.TTS.Fish.BaseURL
	}
	if len(cfg.TTS.Fish.Models) == 0 {
		cfg.TTS.Fish.Models = def.TTS.Fish.Models
	}
	if cfg.TTS.Fish.DefaultModel == "" {
		cfg.TTS.Fish.DefaultModel = cfg.TTS.Fish.Models[0]
	}
	// AI 标签增强是后加字段：老配置没有 enhance 时沿用出厂默认，
	// 已保存但缺少局部字段时补齐协议、提示词与参数边界。
	cfg.TTS.Enhance.Normalize(def.TTS.Enhance)
	if cfg.RateLimitPerMin <= 0 {
		cfg.RateLimitPerMin = def.RateLimitPerMin
	}
	if cfg.RateLimitBurst <= 0 {
		cfg.RateLimitBurst = def.RateLimitBurst
	}
	if cfg.MaxBodyMB <= 0 {
		cfg.MaxBodyMB = def.MaxBodyMB
	}
	if cfg.SessionTTLHours <= 0 {
		cfg.SessionTTLHours = def.SessionTTLHours
	}
	if cfg.UpstreamSyncIntervalMin <= 0 {
		cfg.UpstreamSyncIntervalMin = def.UpstreamSyncIntervalMin
	}
	if cfg.UpstreamSyncIntervalMin > 7*24*60 {
		cfg.UpstreamSyncIntervalMin = 7 * 24 * 60
	}
	if cfg.SMTPPort <= 0 {
		cfg.SMTPPort = def.SMTPPort
	}
	if cfg.SMTPTLS == "" {
		cfg.SMTPTLS = def.SMTPTLS
	}
	s.settings = cfg
	return nil
}

func (s *Store) persistSettings() error {
	raw, err := json.Marshal(s.settings)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO settings(id, json) VALUES(1, ?)
		ON CONFLICT(id) DO UPDATE SET json = excluded.json`, string(raw))
	return err
}

// Settings 读取配置副本
func (s *Store) Settings() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings
}

// SaveSettings 保存配置
func (s *Store) SaveSettings(cfg Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings = cfg
	return s.persistSettings()
}

// UpdateSettings 在写锁内原子地修改配置，供后台任务写入同步状态
func (s *Store) UpdateSettings(fn func(*Settings)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := s.settings
	fn(&cfg)
	s.settings = cfg
	return s.persistSettings()
}

// ---------- counters ----------

// IncrCounter 自增计数器
func (s *Store) IncrCounter(key string, delta int64) error {
	_, err := s.db.Exec(`INSERT INTO counters(key, val) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET val = val + excluded.val`, key, delta)
	return err
}

// Counter 读取计数器
func (s *Store) Counter(key string) int64 {
	var v int64
	_ = s.db.QueryRow(`SELECT val FROM counters WHERE key = ?`, key).Scan(&v)
	return v
}

// Counters 读取全部计数器
func (s *Store) Counters() map[string]int64 {
	out := map[string]int64{}
	rows, err := s.db.Query(`SELECT key, val FROM counters`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var v int64
		if rows.Scan(&k, &v) == nil {
			out[k] = v
		}
	}
	return out
}

func splitTags(s string) []string {
	if strings.TrimSpace(s) == "" {
		return []string{}
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
