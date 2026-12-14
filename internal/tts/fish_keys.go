package tts

import (
	"sort"
	"strings"
	"sync"
	"time"
)

// SplitKeys 把后台保存的多 Key 文本拆成列表。
// 支持换行、逗号、分号分隔；自动去重并跳过空行与脱敏掩码，
// 防止后台回显的 **** 被当成真实 Key 发到上游。
func SplitKeys(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == ';'
	})
	seen := make(map[string]bool, len(parts))
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		k := strings.TrimSpace(p)
		if k == "" || strings.Contains(k, "****") || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	return out
}

// KeyRotator 在多个 Key（FishAudio / MiMo）之间轮询，并记住“额度耗尽/鉴权失败”
// 的 Key，短时间内优先使用其他 Key。状态只存在内存里，重启后重置。
type KeyRotator struct {
	mu   sync.Mutex
	keys []string
	next int
	cool map[string]time.Time
}

func NewKeyRotator() *KeyRotator {
	return &KeyRotator{cool: map[string]time.Time{}}
}

// SetKeys 更新 Key 列表；列表没变化时保留当前轮转位置与冷却状态。
func (r *KeyRotator) SetKeys(keys []string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if sameKeys(r.keys, keys) {
		return
	}
	r.keys = append([]string(nil), keys...)
	if r.next >= len(r.keys) {
		r.next = 0
	}
	if len(r.cool) > 0 {
		keep := make(map[string]time.Time, len(r.keys))
		for _, k := range r.keys {
			if until, ok := r.cool[k]; ok {
				keep[k] = until
			}
		}
		r.cool = keep
	}
}

// Order 返回本次请求尝试 Key 的顺序：从轮转位置开始，未冷却的在前，
// 冷却中的按解冻时间排在后面（全部冷却时仍会尝试，避免永久不可用）。
func (r *KeyRotator) Order() []string {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.keys) == 0 {
		return nil
	}
	start := r.next % len(r.keys)
	r.next = (start + 1) % len(r.keys)
	now := time.Now()
	fresh := make([]string, 0, len(r.keys))
	type cooled struct {
		key   string
		until time.Time
	}
	var rest []cooled
	for i := 0; i < len(r.keys); i++ {
		k := r.keys[(start+i)%len(r.keys)]
		if until, ok := r.cool[k]; ok && until.After(now) {
			rest = append(rest, cooled{key: k, until: until})
			continue
		}
		fresh = append(fresh, k)
	}
	sort.Slice(rest, func(i, j int) bool { return rest[i].until.Before(rest[j].until) })
	for _, c := range rest {
		fresh = append(fresh, c.key)
	}
	return fresh
}

// Fail 让某个 Key 进入冷却，返回冷却时长。
func (r *KeyRotator) Fail(key string, status int) time.Duration {
	d := 10 * time.Minute
	switch status {
	case 401, 403:
		d = 30 * time.Minute
	case 402:
		d = 10 * time.Minute // 额度耗尽；充值后重启或等冷却到期再试
	case 429:
		d = time.Minute
	}
	if r == nil {
		return d
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cool == nil {
		r.cool = map[string]time.Time{}
	}
	r.cool[key] = time.Now().Add(d)
	return d
}

func sameKeys(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
