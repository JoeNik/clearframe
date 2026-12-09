package store

import (
	"path/filepath"
	"testing"
)

func TestActivityMergesLegacyRequestAction(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "activity.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	s.AddLog(LogEntry{IP: "203.0.113.9", Method: "GET", Path: "/api/public/bootstrap", Status: 200, Ms: 12, Kind: "api"})
	s.AddLog(LogEntry{IP: "203.0.113.9", Method: "GET", Path: "/api/public/health", Status: 200, Ms: 8, Kind: "api", Action: "request"})
	s.AddLog(LogEntry{IP: "198.51.100.7", Method: "POST", Path: "/api/auth/login", Status: 200, Ms: 21, Kind: "auth", Action: "login", Username: "tester"})
	s.AddLog(LogEntry{IP: "127.0.0.1", Method: "GET", Path: "/api/admin/activity", Status: 200, Ms: 3, Kind: "admin", Action: "monitor_view", Username: "admin"})

	sum := s.ActivitySummary(ActivityFilter{})
	if sum.Total != 3 {
		t.Fatalf("total = %d, want 3", sum.Total)
	}
	var requestCount int64
	for _, o := range sum.ActionOptions {
		if o.Key == "" {
			t.Fatalf("空动作不应单独出现在筛选项里: %+v", sum.ActionOptions)
		}
		if o.Key == "monitor_view" {
			t.Fatalf("查看监控不应出现在行为筛选项里: %+v", sum.ActionOptions)
		}
		if o.Key == "request" {
			requestCount = o.Count
			if o.Label != "请求" {
				t.Fatalf("request label = %q, want 请求", o.Label)
			}
		}
	}
	if requestCount != 2 {
		t.Fatalf("request count = %d, want 2; options=%+v", requestCount, sum.ActionOptions)
	}

	items, total, err := s.ListActivity(ActivityFilter{Action: "request", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("filter request: total=%d len=%d, want 2/2", total, len(items))
	}
	for _, it := range items {
		if it.Action != "request" || it.ActionLabel != "请求" {
			t.Fatalf("item action normalized = %q / %q, want request / 请求", it.Action, it.ActionLabel)
		}
	}
}
