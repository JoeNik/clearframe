package store

import (
	"path/filepath"
	"testing"
)

func TestBlocklistIPCIDRAndUserRules(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "blocklist.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if err := s.AddBlockEntry("ip", "203.0.113.0/24", "测试 CIDR", "admin", 0); err != nil {
		t.Fatal(err)
	}
	if !s.BlockedIP("203.0.113.9") {
		t.Fatal("CIDR 内的 IP 应被拦截")
	}
	if s.BlockedIP("198.51.100.7") {
		t.Fatal("CIDR 外的 IP 不应被拦截")
	}

	if err := s.AddBlockEntry("ip", "198.51.100.7", "单 IP", "admin", 0); err != nil {
		t.Fatal(err)
	}
	if !s.BlockedIP("198.51.100.7:443") {
		t.Fatal("带端口的单 IP 应被识别")
	}

	if err := s.AddBlockEntry("user", "admin", "不应成功", "admin", 0); err == nil {
		t.Fatal("管理员账号不应允许加入黑名单")
	}
	if err := s.AddBlockEntry("ip", "not-an-ip", "", "admin", 0); err == nil {
		t.Fatal("无效 IP 应报错")
	}

	entries, err := s.ListBlocklist()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	var singleID int64
	for _, e := range entries {
		if e.Value == "198.51.100.7" {
			singleID = e.ID
		}
	}
	if singleID == 0 {
		t.Fatal("未找到单 IP 条目")
	}
	if err := s.DeleteBlockEntry(singleID); err != nil {
		t.Fatal(err)
	}
	if s.BlockedIP("198.51.100.7") {
		t.Fatal("删除后单 IP 不应继续被拦截")
	}
	if !s.BlockedIP("203.0.113.9") {
		t.Fatal("删除单 IP 条目后，CIDR 条目仍应生效")
	}
}
