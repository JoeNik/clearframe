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
