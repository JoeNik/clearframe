package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestFindCachedRenderScopesOwnerAndRetention(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "render-cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	r, err := s.CreateRender(Render{
		Owner: "u:1", VoiceName: "测试音色", Model: "m", Text: "你好",
		Format: "wav", CacheKey: "cache-1", Enhance: true, Traditional: true,
		SegmentIndex: 2, SegmentTotal: 3,
	}, []byte("audio"))
	if err != nil {
		t.Fatal(err)
	}

	got, ok := s.FindCachedRender("u:1", "cache-1", 0)
	if !ok || got.ID != r.ID {
		t.Fatalf("应命中自己的缓存记录: %+v %v", got, ok)
	}
	if !got.Enhance || !got.Traditional || got.SegmentIndex != 2 || got.SegmentTotal != 3 {
		t.Fatalf("标签字段未持久化: %+v", got)
	}
	list, err := s.ListRenders("u:1", 10)
	if err != nil || len(list) != 1 || list[0].SegmentIndex != 2 || list[0].SegmentTotal != 3 {
		t.Fatalf("列表应带分段位置: %+v %v", list, err)
	}
	if _, ok := s.FindCachedRender("u:2", "cache-1", 0); ok {
		t.Fatal("不能复用其他用户的记录")
	}
	if _, ok := s.FindCachedRender("u:1", "", 0); ok {
		t.Fatal("空缓存键不应命中")
	}

	// 超过保留期后即使记录还没被定时清理，也不能再复用。
	if _, ok := s.FindCachedRender("u:1", "cache-1", time.Now().Unix()+1); ok {
		t.Fatal("过期记录不应命中")
	}

	// 删除记录后缓存自然失效，下一次会重新生成。
	if _, err := s.DeleteRenders([]int64{r.ID}, "u:1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.FindCachedRender("u:1", "cache-1", 0); ok {
		t.Fatal("删除后的记录不应命中")
	}
}
