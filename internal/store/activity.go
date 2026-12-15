package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// ActivityFilter 行为监控的筛选条件。Username / IP / Action / Slug 为精确匹配，
// Query 用于跨字段模糊搜索。
type ActivityFilter struct {
	Since    int64
	Until    int64
	Days     int
	UserID   int64
	Username string
	IP       string
	Action   string
	Slug     string
	Query    string
	Limit    int
	Offset   int
}

// ActivityItem 一条带可读标签的行为记录。
type ActivityItem struct {
	LogEntry
	ActionLabel string `json:"actionLabel"`
	Capability  string `json:"capability"`
}

// ActivityBucket 用于页面顶部信号条的时间分桶。
type ActivityBucket struct {
	Label  string `json:"label"`
	Total  int64  `json:"total"`
	Failed int64  `json:"failed"`
}

// ActivityCount 行为动作计数。
type ActivityCount struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Count int64  `json:"count"`
}

// CapabilityCount 能力调用计数。
type CapabilityCount struct {
	Slug  string `json:"slug"`
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

// UserActivityCount 用户行为计数。
type UserActivityCount struct {
	UserID   int64  `json:"userId"`
	Username string `json:"username"`
	Count    int64  `json:"count"`
}

// IPActivityCount IP 行为计数。
type IPActivityCount struct {
	IP    string `json:"ip"`
	Count int64  `json:"count"`
}

// ActivitySummary 行为监控概览。
type ActivitySummary struct {
	Total             int64               `json:"total"`
	Users             int64               `json:"users"`
	IPs               int64               `json:"ips"`
	Failed            int64               `json:"failed"`
	CapabilityCalls   int64               `json:"capabilityCalls"`
	ParseCalls        int64               `json:"parseCalls"`
	AvgMs             int64               `json:"avgMs"`
	Buckets           []ActivityBucket    `json:"buckets"`
	Actions           []ActivityCount     `json:"actions"`
	ActionOptions     []ActivityCount     `json:"actionOptions"`
	Capabilities      []CapabilityCount   `json:"capabilities"`
	CapabilityOptions []CapabilityCount   `json:"capabilityOptions"`
	TopUsers          []UserActivityCount `json:"topUsers"`
	TopIPs            []IPActivityCount   `json:"topIps"`
}

// ActivityActionLabel 把存储用动作代码翻成后台可读文案。
func ActivityActionLabel(action string) string {
	switch strings.TrimSpace(action) {
	case "login":
		return "登录"
	case "register":
		return "注册"
	case "logout":
		return "退出登录"
	case "password_change":
		return "修改密码"
	case "password_reset_request":
		return "找回密码"
	case "password_reset":
		return "重置密码"
	case "parse":
		return "解析"
	case "gateway_call":
		return "接口调用"
	case "tts_clone":
		return "克隆音色"
	case "tts_design":
		return "设计音色"
	case "tts_synthesize":
		return "语音合成"
	case "tts_voice":
		return "音色管理"
	case "tts_renders":
		return "合成记录"
	case "tts_delete":
		return "删除音频"
	case "tts_download":
		return "下载音频"
	case "music_play":
		return "音乐播放"
	case "music_download":
		return "音乐下载"
	case "author":
		return "作者工具"
	case "playground":
		return "调试台"
	case "admin":
		return "管理操作"
	case "monitor_view":
		return "查看监控"
	case "asset_view":
		return "查看文件"
	case "asset_audio":
		return "试听文件"
	case "asset_delete":
		return "删除文件"
	case "block_view":
		return "查看黑名单"
	case "block_add":
		return "加入黑名单"
	case "block_remove":
		return "解除黑名单"
	case "blocked_ip":
		return "IP 拦截"
	case "blocked_user":
		return "账号拦截"
	case "blocked_login":
		return "拦截登录"
	case "request", "":
		return "请求"
	default:
		return action
	}
}

func activityClause(f ActivityFilter) (string, []any) {
	// 查看监控本身只属于超管，不进入行为台账，避免刷屏和挤占有效记录。
	conds := []string{"action <> 'monitor_view'"}
	args := []any{}
	if f.Since > 0 {
		conds = append(conds, "ts >= ?")
		args = append(args, f.Since)
	}
	if f.Until > 0 {
		conds = append(conds, "ts <= ?")
		args = append(args, f.Until)
	}
	if f.UserID > 0 {
		conds = append(conds, "user_id = ?")
		args = append(args, f.UserID)
	}
	if f.Username != "" {
		conds = append(conds, "username = ?")
		args = append(args, f.Username)
	}
	if f.IP != "" {
		conds = append(conds, "ip = ?")
		args = append(args, f.IP)
	}
	if f.Action != "" {
		// 历史日志在动作字段迁移前写入空串，与前端「请求」筛选视为同类。
		if f.Action == "request" {
			conds = append(conds, "(action = ? OR action = '')")
		} else {
			conds = append(conds, "action = ?")
		}
		args = append(args, f.Action)
	}
	if f.Slug != "" {
		conds = append(conds, "slug = ?")
		args = append(args, f.Slug)
	}
	if f.Query != "" {
		k := "%" + f.Query + "%"
		conds = append(conds, "(username LIKE ? OR ip LIKE ? OR path LIKE ? OR target LIKE ? OR slug LIKE ?)")
		args = append(args, k, k, k, k, k)
	}
	return strings.Join(conds, " AND "), args
}

func (s *Store) capabilityNames() map[string]string {
	names := map[string]string{}
	rows, err := s.db.Query(`SELECT slug, name FROM interfaces`)
	if err != nil {
		return names
	}
	defer rows.Close()
	for rows.Next() {
		var slug, name string
		if rows.Scan(&slug, &name) == nil {
			names[slug] = name
		}
	}
	return names
}

// ListActivity 分页读取行为记录。
func (s *Store) ListActivity(f ActivityFilter) ([]ActivityItem, int, error) {
	where, args := activityClause(f)
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM logs WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 40
	}
	if limit > 200 {
		limit = 200
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}
	q := `SELECT id, ts, ip, method, path, status, ms, kind, ua,
		user_id, username, action, slug, target, req, resp
		FROM logs WHERE ` + where + ` ORDER BY id DESC LIMIT ? OFFSET ?`
	rows, err := s.db.Query(q, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	names := s.capabilityNames()
	out := []ActivityItem{}
	for rows.Next() {
		var e LogEntry
		var ts int64
		if err := rows.Scan(&e.ID, &ts, &e.IP, &e.Method, &e.Path, &e.Status, &e.Ms, &e.Kind, &e.UA,
			&e.UserID, &e.Username, &e.Action, &e.Slug, &e.Target, &e.Req, &e.Resp); err != nil {
			return nil, 0, err
		}
		e.TS = time.Unix(ts, 0)
		if e.Action == "" {
			e.Action = "request"
		}
		item := ActivityItem{
			LogEntry:    e,
			ActionLabel: ActivityActionLabel(e.Action),
			Capability:  names[e.Slug],
		}
		if item.Capability == "" {
			item.Capability = e.Slug
		}
		out = append(out, item)
	}
	return out, total, rows.Err()
}

func (s *Store) activityActionOptions(f ActivityFilter) []ActivityCount {
	opt := f
	opt.Action = ""
	where, args := activityClause(opt)
	rows, err := s.db.Query(`SELECT CASE WHEN action = '' THEN 'request' ELSE action END AS act,
		COUNT(1) c FROM logs WHERE `+where+` GROUP BY act ORDER BY c DESC LIMIT 100`, args...)
	if err != nil {
		return []ActivityCount{}
	}
	defer rows.Close()
	out := []ActivityCount{}
	for rows.Next() {
		var key string
		var count int64
		if rows.Scan(&key, &count) == nil {
			out = append(out, ActivityCount{Key: key, Label: ActivityActionLabel(key), Count: count})
		}
	}
	return out
}

func (s *Store) activityCapabilityOptions(f ActivityFilter, names map[string]string) []CapabilityCount {
	opt := f
	opt.Slug = ""
	where, args := activityClause(opt)
	rows, err := s.db.Query(`SELECT slug, COUNT(1) c FROM logs WHERE `+where+
		` AND slug <> '' GROUP BY slug ORDER BY c DESC LIMIT 200`, args...)
	if err != nil {
		return []CapabilityCount{}
	}
	defer rows.Close()
	out := []CapabilityCount{}
	for rows.Next() {
		var slug string
		var count int64
		if rows.Scan(&slug, &count) == nil {
			name := names[slug]
			if name == "" {
				name = slug
			}
			out = append(out, CapabilityCount{Slug: slug, Name: name, Count: count})
		}
	}
	return out
}

// ActivitySummary 汇总当前筛选条件下的行为数据。
func (s *Store) ActivitySummary(f ActivityFilter) ActivitySummary {
	where, args := activityClause(f)
	sum := ActivitySummary{
		Buckets:           []ActivityBucket{},
		Actions:           []ActivityCount{},
		ActionOptions:     []ActivityCount{},
		Capabilities:      []CapabilityCount{},
		CapabilityOptions: []CapabilityCount{},
		TopUsers:          []UserActivityCount{},
		TopIPs:            []IPActivityCount{},
	}
	_ = s.db.QueryRow(`SELECT COUNT(1) FROM logs WHERE `+where, args...).Scan(&sum.Total)
	_ = s.db.QueryRow(`SELECT COUNT(DISTINCT CASE
		WHEN user_id > 0 THEN 'u:' || user_id
		WHEN username <> '' THEN 'n:' || lower(username) END)
		FROM logs WHERE `+where, args...).Scan(&sum.Users)
	_ = s.db.QueryRow(`SELECT COUNT(DISTINCT CASE WHEN ip <> '' THEN ip END)
		FROM logs WHERE `+where, args...).Scan(&sum.IPs)
	_ = s.db.QueryRow(`SELECT COUNT(CASE WHEN status >= 400 THEN 1 END)
		FROM logs WHERE `+where, args...).Scan(&sum.Failed)
	_ = s.db.QueryRow(`SELECT COUNT(CASE WHEN slug <> '' THEN 1 END)
		FROM logs WHERE `+where, args...).Scan(&sum.CapabilityCalls)
	_ = s.db.QueryRow(`SELECT COUNT(CASE WHEN action = 'parse' THEN 1 END)
		FROM logs WHERE `+where, args...).Scan(&sum.ParseCalls)
	_ = s.db.QueryRow(`SELECT COALESCE(CAST(AVG(ms) AS INTEGER),0)
		FROM logs WHERE `+where, args...).Scan(&sum.AvgMs)

	names := s.capabilityNames()

	rows, err := s.db.Query(`SELECT CASE WHEN action = '' THEN 'request' ELSE action END AS act,
		COUNT(1) c FROM logs WHERE `+where+` GROUP BY act ORDER BY c DESC LIMIT 8`, args...)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var key string
			var count int64
			if rows.Scan(&key, &count) == nil {
				sum.Actions = append(sum.Actions, ActivityCount{Key: key, Label: ActivityActionLabel(key), Count: count})
			}
		}
	}

	rows2, err := s.db.Query(`SELECT slug, COUNT(1) c FROM logs WHERE `+where+
		` AND slug <> '' GROUP BY slug ORDER BY c DESC LIMIT 6`, args...)
	if err == nil {
		defer rows2.Close()
		for rows2.Next() {
			var slug string
			var count int64
			if rows2.Scan(&slug, &count) == nil {
				name := names[slug]
				if name == "" {
					name = slug
				}
				sum.Capabilities = append(sum.Capabilities, CapabilityCount{Slug: slug, Name: name, Count: count})
			}
		}
	}

	rows3, err := s.db.Query(`SELECT user_id, username, COUNT(1) c FROM logs WHERE `+where+
		` AND (user_id > 0 OR username <> '') GROUP BY user_id, username ORDER BY c DESC LIMIT 5`, args...)
	if err == nil {
		defer rows3.Close()
		for rows3.Next() {
			var u UserActivityCount
			if rows3.Scan(&u.UserID, &u.Username, &u.Count) == nil {
				sum.TopUsers = append(sum.TopUsers, u)
			}
		}
	}

	rows4, err := s.db.Query(`SELECT ip, COUNT(1) c FROM logs WHERE `+where+
		` AND ip <> '' GROUP BY ip ORDER BY c DESC LIMIT 5`, args...)
	if err == nil {
		defer rows4.Close()
		for rows4.Next() {
			var p IPActivityCount
			if rows4.Scan(&p.IP, &p.Count) == nil {
				sum.TopIPs = append(sum.TopIPs, p)
			}
		}
	}

	sum.ActionOptions = s.activityActionOptions(f)
	sum.CapabilityOptions = s.activityCapabilityOptions(f, names)
	sum.Buckets = s.activityBuckets(f, where, args)
	return sum
}

func (s *Store) activityBuckets(f ActivityFilter, where string, args []any) []ActivityBucket {
	now := time.Now()
	days := f.Days
	if days <= 0 {
		if f.Since > 0 {
			days = int(now.Sub(time.Unix(f.Since, 0)).Hours()/24) + 1
		} else {
			days = 1
		}
	}
	hourly := days <= 1
	var start time.Time
	var layout string
	var step func(time.Time) time.Time
	var count int
	if hourly {
		start = time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), 0, 0, 0, now.Location()).
			Add(-23 * time.Hour)
		count = 24
		layout = "15:04"
		step = func(t time.Time) time.Time { return t.Add(time.Hour) }
	} else {
		start = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).
			AddDate(0, 0, -(days - 1))
		count = days
		if count > 31 {
			count = 31
		}
		layout = "01-02"
		step = func(t time.Time) time.Time { return t.AddDate(0, 0, 1) }
	}

	keyLayout := "%Y-%m-%d"
	if hourly {
		keyLayout = "%Y-%m-%d %H"
	}
	counts := map[string][2]int64{}
	rows, err := s.db.Query(`SELECT strftime('`+keyLayout+`', ts, 'unixepoch', 'localtime') k,
		COUNT(1), SUM(CASE WHEN status >= 400 THEN 1 ELSE 0 END)
		FROM logs WHERE `+where+` GROUP BY k`, args...)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var key string
			var total, failed sql.NullInt64
			if rows.Scan(&key, &total, &failed) == nil {
				counts[key] = [2]int64{total.Int64, failed.Int64}
			}
		}
	}
	out := make([]ActivityBucket, 0, count)
	t := start
	for i := 0; i < count; i++ {
		var key, label string
		if hourly {
			key = t.Format("2006-01-02 15")
		} else {
			key = t.Format("2006-01-02")
		}
		label = t.Format(layout)
		c := counts[key]
		out = append(out, ActivityBucket{Label: label, Total: c[0], Failed: c[1]})
		t = step(t)
	}
	return out
}

// ---------- 本地文件记录 ----------

// LocalAsset 统一表示音色样本或合成音频。Owner 保留原始归属键，
// OwnerLabel 是给后台展示的安全短标签（游客 token 会被截断）。
type LocalAsset struct {
	Type       string    `json:"type"` // voice | render
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Owner      string    `json:"-"`
	OwnerLabel string    `json:"ownerLabel"`
	Mime       string    `json:"mime"`
	Size       int64     `json:"size"`
	DurationMs int       `json:"durationMs"`
	Format     string    `json:"format"`
	Source     string    `json:"source"`
	Text       string    `json:"text"`
	Model      string    `json:"model"`
	Published  bool      `json:"published"`
	CreatedAt  time.Time `json:"createdAt"`
}

// LocalAssetSummary 音频文件数量与占用。
type LocalAssetSummary struct {
	Voices       int64 `json:"voices"`
	Renders      int64 `json:"renders"`
	VoiceBytes   int64 `json:"voiceBytes"`
	RenderBytes  int64 `json:"renderBytes"`
	TotalBytes   int64 `json:"totalBytes"`
	TotalRecords int64 `json:"totalRecords"`
}

func ownerLabel(owner string, names map[int64]string) string {
	if owner == "" {
		return "系统"
	}
	if strings.HasPrefix(owner, "u:") {
		id := strings.TrimPrefix(owner, "u:")
		if name, ok := names[parseInt64(id)]; ok && name != "" {
			return name
		}
		return "用户 #" + id
	}
	if strings.HasPrefix(owner, "g:") {
		s := strings.TrimPrefix(owner, "g:")
		if len(s) > 8 {
			s = s[:8] + "…"
		}
		return "游客 " + s
	}
	return owner
}

func parseInt64(s string) int64 {
	var n int64
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int64(c-'0')
	}
	return n
}

// ListLocalAssets 列出尚未删除的本地音频文件（音色样本 + 合成音频）。
func (s *Store) ListLocalAssets(kind, query string, limit, offset int) ([]LocalAsset, int, LocalAssetSummary, error) {
	var summary LocalAssetSummary
	_ = s.db.QueryRow(`SELECT COUNT(1), COALESCE(SUM(size),0) FROM voices`).Scan(&summary.Voices, &summary.VoiceBytes)
	_ = s.db.QueryRow(`SELECT COUNT(1), COALESCE(SUM(size),0) FROM renders`).Scan(&summary.Renders, &summary.RenderBytes)
	summary.TotalRecords = summary.Voices + summary.Renders
	summary.TotalBytes = summary.VoiceBytes + summary.RenderBytes

	names := map[int64]string{}
	rows, err := s.db.Query(`SELECT id, username FROM users`)
	if err == nil {
		for rows.Next() {
			var id int64
			var name string
			if rows.Scan(&id, &name) == nil {
				names[id] = name
			}
		}
		rows.Close()
	}

	all := []LocalAsset{}
	if kind == "" || kind == "all" || kind == "voice" {
		vs, err := s.ListVoices("", 5000)
		if err != nil {
			return nil, 0, summary, err
		}
		for _, v := range vs {
			all = append(all, LocalAsset{
				Type: "voice", ID: v.ID, Name: v.Name, Owner: v.Owner,
				OwnerLabel: ownerLabel(v.Owner, names), Mime: v.Mime, Size: v.Size,
				DurationMs: v.DurationMs, Source: v.Source, Published: v.Published,
				CreatedAt: v.CreatedAt,
			})
		}
	}
	if kind == "" || kind == "all" || kind == "render" {
		rs, err := s.ListRenders("", 5000)
		if err != nil {
			return nil, 0, summary, err
		}
		for _, r := range rs {
			name := strings.TrimSpace(r.VoiceName)
			if r.SegmentIndex > 0 && r.SegmentTotal > 1 {
				seg := fmt.Sprintf("分段(%d/%d)", r.SegmentIndex, r.SegmentTotal)
				if name != "" {
					name = seg + " · " + name
				} else {
					name = seg
				}
			}
			if r.Model != "" {
				if name != "" {
					name += " · "
				}
				name += r.Model
			}
			if name == "" {
				name = fmt.Sprintf("合成音频 #%d", r.ID)
			}
			all = append(all, LocalAsset{
				Type: "render", ID: r.ID, Name: name, Owner: r.Owner,
				OwnerLabel: ownerLabel(r.Owner, names), Mime: "audio/" + r.Format,
				Size: r.Size, DurationMs: r.DurationMs, Format: r.Format,
				Text: r.Text, Model: r.Model, CreatedAt: r.CreatedAt,
			})
		}
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q != "" {
		filtered := all[:0]
		for _, a := range all {
			hay := strings.ToLower(a.Name + " " + a.OwnerLabel + " " + a.Text + " " + a.Source + " " + a.Model)
			if strings.Contains(hay, q) {
				filtered = append(filtered, a)
			}
		}
		all = filtered
	}
	// 最新在前。类型筛选已在上面完成。
	for i := 1; i < len(all); i++ {
		for j := i; j > 0 && all[j].CreatedAt.After(all[j-1].CreatedAt); j-- {
			all[j], all[j-1] = all[j-1], all[j]
		}
	}
	total := len(all)
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset >= len(all) {
		return []LocalAsset{}, total, summary, nil
	}
	end := offset + limit
	if end > len(all) {
		end = len(all)
	}
	return all[offset:end], total, summary, nil
}
