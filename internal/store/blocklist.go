package store

import (
	"database/sql"
	"errors"
	"net"
	"strings"
	"time"
)

// BlockEntry 用户 / IP 黑名单条目。
type BlockEntry struct {
	ID        int64      `json:"id"`
	Kind      string     `json:"kind"` // ip | user
	Value     string     `json:"value"`
	UserID    int64      `json:"userId"`
	Reason    string     `json:"reason"`
	CreatedBy string     `json:"createdBy"`
	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt *time.Time `json:"expiresAt"`
	Active    bool       `json:"active"`
}

type blockCache struct {
	ips   map[string]struct{}
	cidrs []*net.IPNet
	users map[int64]struct{}
	names map[string]struct{}
}

func emptyBlockCache() *blockCache {
	return &blockCache{
		ips:   map[string]struct{}{},
		users: map[int64]struct{}{},
		names: map[string]struct{}{},
	}
}

// reloadBlocklist 从数据库重建内存索引。黑名单通常很小，整表加载比每请求查库便宜。
func (s *Store) reloadBlocklist() error {
	rows, err := s.db.Query(`SELECT kind, value, user_id FROM blocklist
		WHERE expires_at = 0 OR expires_at > ?`, time.Now().Unix())
	if err != nil {
		return err
	}
	defer rows.Close()
	next := emptyBlockCache()
	for rows.Next() {
		var kind, value string
		var userID int64
		if err := rows.Scan(&kind, &value, &userID); err != nil {
			return err
		}
		switch kind {
		case "ip":
			if strings.Contains(value, "/") {
				if _, cidr, err := net.ParseCIDR(value); err == nil {
					next.cidrs = append(next.cidrs, cidr)
				}
				continue
			}
			if ip := net.ParseIP(value); ip != nil {
				next.ips[ip.String()] = struct{}{}
			}
		case "user":
			if userID > 0 {
				next.users[userID] = struct{}{}
			}
			if name := strings.ToLower(strings.TrimSpace(value)); name != "" {
				next.names[name] = struct{}{}
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	s.blockMu.Lock()
	s.blockCache = next
	s.blockMu.Unlock()
	return nil
}

// BlockedIP 判断 IP 是否命中黑名单（支持单 IP 与 CIDR）。
func (s *Store) BlockedIP(ip string) bool {
	host := strings.TrimSpace(ip)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	parsed := net.ParseIP(host)
	if parsed == nil {
		return false
	}
	s.blockMu.RLock()
	c := s.blockCache
	s.blockMu.RUnlock()
	if c == nil {
		return false
	}
	if _, ok := c.ips[parsed.String()]; ok {
		return true
	}
	for _, cidr := range c.cidrs {
		if cidr.Contains(parsed) {
			return true
		}
	}
	return false
}

// BlockedUser 判断账号是否命中黑名单。
func (s *Store) BlockedUser(userID int64, username string) bool {
	s.blockMu.RLock()
	c := s.blockCache
	s.blockMu.RUnlock()
	if c == nil {
		return false
	}
	if userID > 0 {
		if _, ok := c.users[userID]; ok {
			return true
		}
	}
	if name := strings.ToLower(strings.TrimSpace(username)); name != "" {
		if _, ok := c.names[name]; ok {
			return true
		}
	}
	return false
}

// ListBlocklist 列出全部黑名单条目（含已过期，便于后台清理）。
func (s *Store) ListBlocklist() ([]BlockEntry, error) {
	rows, err := s.db.Query(`SELECT id, kind, value, user_id, reason, created_by, created_at, expires_at
		FROM blocklist ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BlockEntry{}
	now := time.Now().Unix()
	for rows.Next() {
		var e BlockEntry
		var created, expires int64
		if err := rows.Scan(&e.ID, &e.Kind, &e.Value, &e.UserID, &e.Reason,
			&e.CreatedBy, &created, &expires); err != nil {
			return nil, err
		}
		e.CreatedAt = time.Unix(created, 0)
		if expires > 0 {
			t := time.Unix(expires, 0)
			e.ExpiresAt = &t
			e.Active = expires > now
		} else {
			e.Active = true
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func normalizeBlockIP(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", errors.New("请填写 IP 或 CIDR")
	}
	if strings.Contains(v, "/") {
		_, cidr, err := net.ParseCIDR(v)
		if err != nil {
			return "", errors.New("CIDR 格式不正确")
		}
		return cidr.String(), nil
	}
	if h, _, err := net.SplitHostPort(v); err == nil {
		v = h
	}
	v = strings.Trim(v, "[]")
	ip := net.ParseIP(v)
	if ip == nil {
		return "", errors.New("IP 地址格式不正确")
	}
	return ip.String(), nil
}

// AddBlockEntry 新增或更新一条黑名单。用户目标必须已存在，且不能是管理员。
func (s *Store) AddBlockEntry(kind, value, reason, createdBy string, expiresAt int64) error {
	kind = strings.ToLower(strings.TrimSpace(kind))
	value = strings.TrimSpace(value)
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) > 200 {
		reason = string([]rune(reason)[:200])
	}
	if createdBy == "" {
		createdBy = "admin"
	}
	if expiresAt > 0 && expiresAt <= time.Now().Unix() {
		return errors.New("有效期必须晚于当前时间")
	}
	var userID int64
	switch kind {
	case "ip":
		normalized, err := normalizeBlockIP(value)
		if err != nil {
			return err
		}
		value = normalized
	case "user":
		if value == "" {
			return errors.New("请填写用户名")
		}
		user, _, err := s.GetUserByName(value)
		if err != nil {
			return errors.New("用户不存在，请先确认用户名")
		}
		if user.Role == "admin" {
			return errors.New("不能限制管理员账号")
		}
		userID = user.ID
		value = user.Username
	default:
		return errors.New("黑名单类型必须是 ip 或 user")
	}
	_, err := s.db.Exec(`INSERT INTO blocklist(kind, value, user_id, reason, expires_at, created_by, created_at)
		VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(kind, value) DO UPDATE SET
			user_id = excluded.user_id,
			reason = excluded.reason,
			expires_at = excluded.expires_at,
			created_by = excluded.created_by,
			created_at = excluded.created_at`,
		kind, value, userID, reason, expiresAt, createdBy, time.Now().Unix())
	if err != nil {
		return err
	}
	return s.reloadBlocklist()
}

// DeleteBlockEntry 解除一条黑名单。
func (s *Store) DeleteBlockEntry(id int64) error {
	res, err := s.db.Exec(`DELETE FROM blocklist WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return s.reloadBlocklist()
}
