package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestPurgeOldLogs(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "purge-logs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	s.AddLog(LogEntry{IP: "127.0.0.1", Method: "GET", Path: "/old", Status: 200})
	s.AddLog(LogEntry{IP: "127.0.0.1", Method: "GET", Path: "/fresh", Status: 200})
	cut := time.Now().AddDate(0, 0, -60).Unix()
	if _, err := s.db.Exec(`UPDATE logs SET ts = ? WHERE path = '/old'`, cut); err != nil {
		t.Fatal(err)
	}

	s.PurgeOldLogs(30)
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM logs`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("应只保留 1 条新日志，实际 %d", n)
	}

	// 0 表示不按时间清理。
	s.PurgeOldLogs(0)
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM logs`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("关闭清理后不应删除，实际 %d", n)
	}
}

func TestPurgeOldVoicesProtectsPublishedAndReferenced(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "purge-voices.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	old := time.Now().AddDate(0, 0, -90).Unix()
	mk := func(name string, published bool) Voice {
		v, err := s.CreateVoice(Voice{Name: name, Mime: "audio/wav", Source: "upload"}, []byte("x"))
		if err != nil {
			t.Fatal(err)
		}
		p := 0
		if published {
			p = 1
		}
		if _, err := s.db.Exec(`UPDATE voices SET created_at = ?, published = ? WHERE id = ?`, old, p, v.ID); err != nil {
			t.Fatal(err)
		}
		return v
	}
	unused := mk("unused", false)
	published := mk("published", true)
	referenced := mk("referenced", false)
	fresh, err := s.CreateVoice(Voice{Name: "fresh", Mime: "audio/wav", Source: "upload"}, []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateRender(Render{VoiceID: referenced.ID, VoiceName: referenced.Name, Format: "wav"}, []byte("y")); err != nil {
		t.Fatal(err)
	}

	s.PurgeOldVoices(30)
	rows, err := s.db.Query(`SELECT id FROM voices ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		got[id] = true
	}
	rows.Close()
	if got[unused.ID] {
		t.Fatalf("未发布且无引用的过期音色应被删除: %d", unused.ID)
	}
	if !got[published.ID] || !got[referenced.ID] || !got[fresh.ID] {
		t.Fatalf("保护对象被误删: %#v", got)
	}
}

func TestPurgeOldVoiceDemos(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "purge-demos.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	s.SaveVoiceDemo("old", []byte("a"), "audio/wav")
	s.SaveVoiceDemo("fresh", []byte("b"), "audio/wav")
	cut := time.Now().AddDate(0, 0, -60).Unix()
	if _, err := s.db.Exec(`UPDATE voice_demos SET created_at = ? WHERE key = 'old'`, cut); err != nil {
		t.Fatal(err)
	}
	s.PurgeOldVoiceDemos(30)
	if s.HasVoiceDemo("old") {
		t.Fatal("过期试听缓存应被删除")
	}
	if !s.HasVoiceDemo("fresh") {
		t.Fatal("新试听缓存不应被删除")
	}
}
