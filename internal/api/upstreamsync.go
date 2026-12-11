package api

import (
	"fmt"
	"log"
	"strings"
	"time"

	"jxivideo/internal/store"
)

// runUpstreamSync 执行一次上游市场同步，并把结果写入设置，供后台展示。
// 手动「从上游同步」和定时任务共用，syncMu 防止两处同时写入。
func (s *Server) runUpstreamSync() (store.MarketSyncResult, error) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()

	cfg := s.st.Settings()
	res, err := s.st.SyncFromMarket(cfg.UpstreamBase)
	res = s.syncIstCapabilities(cfg, res)
	now := time.Now().Unix()
	_ = s.st.UpdateSettings(func(c *store.Settings) {
		c.UpstreamLastSyncAt = now
		if err != nil {
			c.UpstreamLastSyncError = err.Error()
			c.UpstreamLastSyncMessage = "同步失败"
			return
		}
		c.UpstreamLastSyncCount = res.Synced
		c.UpstreamLastSyncError = ""
		msg := fmt.Sprintf("同步 %d 个接口", res.Synced)
		if len(res.NewInterfaces) > 0 {
			msg += fmt.Sprintf("，新增 %d 个", len(res.NewInterfaces))
		}
		if len(res.Offlined) > 0 {
			msg += fmt.Sprintf("，自动下线 %d 个", len(res.Offlined))
		}
		if len(res.Removed) > 0 {
			msg += fmt.Sprintf("，删除 %d 个已下架接口", len(res.Removed))
		}
		c.UpstreamLastSyncMessage = msg
	})
	if err != nil {
		log.Printf("上游接口同步失败: %v", err)
	}
	return res, err
}

// syncIstCapabilities 把起零数据能力并入同步结果：
// Token 已配置 → 确保能力已补种且在线（IsLocal 语义：本站包装转发，不参与市场下架）；
// Token 未配置 → 自动下线并在 warnings 里说明，避免用户点了才发现没配。
func (s *Server) syncIstCapabilities(cfg store.Settings, res store.MarketSyncResult) store.MarketSyncResult {
	hasToken := len(s.istTokenList(cfg)) > 0
	for _, slug := range []string{"istxhs", "istvideo"} {
		it, err := s.st.GetInterface(slug)
		if err != nil {
			continue // 还没种进库（seedLocalInterfaces 启动时负责）
		}
		if hasToken {
			if it.Status != "online" {
				_ = s.st.PatchInterface(it.ID, map[string]any{"status": "online"})
				res.Warnings = append(res.Warnings, slug+"（起零数据）已随 Token 配置重新上线")
			}
			continue
		}
		if it.Status == "online" {
			_ = s.st.PatchInterface(it.ID, map[string]any{"status": "offline"})
			res.Offlined = append(res.Offlined, it.Name)
			res.Warnings = append(res.Warnings, "起零数据 Token 未配置，「"+it.Name+"」已自动下线")
		}
	}
	return res
}

// maybeSyncUpstream 判断是否到达同步间隔。失败也会更新 lastSyncAt，
// 避免上游故障时每分钟重试。
func (s *Server) maybeSyncUpstream() {
	cfg := s.st.Settings()
	if !cfg.UpstreamSyncEnabled || strings.TrimSpace(cfg.UpstreamBase) == "" {
		return
	}
	interval := cfg.UpstreamSyncIntervalMin
	if interval < 15 {
		interval = 15
	}
	if cfg.UpstreamLastSyncAt > 0 {
		last := time.Unix(cfg.UpstreamLastSyncAt, 0)
		if time.Since(last) < time.Duration(interval)*time.Minute {
			return
		}
	}
	_, _ = s.runUpstreamSync()
}

// upstreamSyncLoop 启动后先等 90 秒，之后每分钟检查一次是否到点。
func (s *Server) upstreamSyncLoop() {
	time.Sleep(90 * time.Second)
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for range t.C {
		s.maybeSyncUpstream()
	}
}
