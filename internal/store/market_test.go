package store

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// 验证上游计费状态同步：
// 1. 新记录：本地计费字段用上游状态初始化，upstream_* 快照写入
// 2. 上游转收费：本地计费自动开启（单价>0 时跟随上游单价），并产生提醒
// 3. 上游免费：不回改本地设置（管理员可自行定价）
// 4. tags 不再包含 免费/收费 标签
func TestSyncFromMarketPricing(t *testing.T) {
	var mu sync.Mutex
	upPrice := 0.05
	upLabel := "0.05元/千次"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		price, label := upPrice, upLabel
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"code":0,"data":{"items":[
			{"apiCode":"tfree","name":"免费接口","status":1,"price":0,"priceLabel":"免费","billingEnabled":0,"callCount":1},
			{"apiCode":"tfreebill","name":"免费但接入计费","status":1,"price":0,"priceLabel":"免费","billingEnabled":1,"callCount":2},
			{"apiCode":"tpaid","name":"收费接口","status":1,"price":`+strconv.FormatFloat(price, 'f', -1, 64)+`,"priceLabel":"`+label+`","billingEnabled":1,"callCount":3},
			{"apiCode":"tbill","name":"按量计费","status":1,"price":0,"priceLabel":"","billingEnabled":1,"callCount":4}
		]}}`)
	}))
	defer srv.Close()

	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// 同步测试使用假上游，先清掉内置快照，避免下架对账把种子接口算进来。
	if _, err := s.db.Exec(`DELETE FROM interfaces`); err != nil {
		t.Fatal(err)
	}

	// ---- 第一次同步：全部是新记录，本地计费由上游初始化；收费接口自动下线 ----
	res, err := s.SyncFromMarket(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if res.Synced != 4 || len(res.NewInterfaces) != 4 {
		t.Fatalf("synced=%d new=%v warns=%v", res.Synced, res.NewInterfaces, res.Warnings)
	}
	if len(res.Offlined) != 2 {
		t.Errorf("新发现的收费接口应自动下线: %v", res.Offlined)
	}

	cases := []struct {
		slug   string
		mode   string
		upMode string
		upPx   float64
		upUnit string
	}{
		{"tfree", "free", "free", 0, "次"},
		{"tfreebill", "free", "free", 0, "次"},
		{"tpaid", "paid", "paid", 0.05, "千次"},
		{"tbill", "paid", "paid", 0, "次"},
	}
	for _, c := range cases {
		it, err := s.GetInterface(c.slug)
		if err != nil {
			t.Fatalf("%s: %v", c.slug, err)
		}
		if it.PricingMode != c.mode {
			t.Errorf("%s: pricing_mode=%s want %s", c.slug, it.PricingMode, c.mode)
		}
		if it.UpstreamPricing != c.upMode {
			t.Errorf("%s: upstream_pricing=%s want %s", c.slug, it.UpstreamPricing, c.upMode)
		}
		if it.UpstreamPrice != c.upPx {
			t.Errorf("%s: upstream_price=%v want %v", c.slug, it.UpstreamPrice, c.upPx)
		}
		if it.UpstreamPriceUnit != c.upUnit {
			t.Errorf("%s: upstream_price_unit=%s want %s", c.slug, it.UpstreamPriceUnit, c.upUnit)
		}
		for _, tag := range it.Tags {
			if tag == "免费" || tag == "收费" {
				t.Errorf("%s: tags 不应再包含计费标签，得到 %v", c.slug, it.Tags)
			}
		}
		if !it.IsNew || it.Adapted {
			t.Errorf("%s: 新同步接口应标记为新接口且未适配，得到 isNew=%v adapted=%v",
				c.slug, it.IsNew, it.Adapted)
		}
	}
	// 新发现的收费接口直接下线；免费接口上线
	if it, _ := s.GetInterface("tpaid"); it.Status != "offline" || !it.AutoOffline {
		t.Errorf("tpaid 应自动下线并标记 autoOffline，得到 status=%s auto=%v", it.Status, it.AutoOffline)
	}
	if it, _ := s.GetInterface("tbill"); it.Status != "offline" || !it.AutoOffline {
		t.Errorf("tbill 应自动下线并标记 autoOffline，得到 status=%s auto=%v", it.Status, it.AutoOffline)
	}
	if it, _ := s.GetInterface("tfree"); it.Status != "online" || it.AutoOffline {
		t.Errorf("tfree 应保持上线，得到 status=%s auto=%v", it.Status, it.AutoOffline)
	}

	// ---- 管理员本地调整计费设置 ----
	// tpaid：本地改免费（模拟管理员手动关闭）
	itPaid, err := s.GetInterface("tpaid")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PatchInterface(itPaid.ID, map[string]any{"pricingMode": "free", "price": 1.5}); err != nil {
		t.Fatal(err)
	}
	// tfree：上游免费但管理员自行定价收费
	itFree, err := s.GetInterface("tfree")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.PatchInterface(itFree.ID, map[string]any{"pricingMode": "paid", "price": 0.9}); err != nil {
		t.Fatal(err)
	}

	// 模拟旧版本误判：免费上游被写成 paid/0，旧快照也是 paid/0。
	// 第二次同步应自动纠正回 free，而不是永久保留错误的收费状态。
	if _, err := s.db.Exec(`UPDATE interfaces SET pricing_mode='paid', price=0,
		upstream_pricing='paid', upstream_price=0 WHERE slug='tfreebill'`); err != nil {
		t.Fatal(err)
	}

	// ---- 上游涨价后再次同步 ----
	// 预期：tpaid 本地计费自动重新开启并跟随上游单价；tfree 上游仍免费、本地定价保留
	mu.Lock()
	upPrice = 0.08
	upLabel = "0.08元/千次"
	mu.Unlock()
	res2, err := s.SyncFromMarket(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	warns2 := res2.Warnings

	it2, err := s.GetInterface("tpaid")
	if err != nil {
		t.Fatal(err)
	}
	if it2.PricingMode != "paid" || it2.Price != 0.08 || it2.UpstreamPriceUnit != "千次" {
		t.Errorf("上游收费未联动本地: mode=%s price=%v unit=%s（应 paid/0.08/千次）",
			it2.PricingMode, it2.Price, it2.UpstreamPriceUnit)
	}
	if it2.UpstreamPricing != "paid" || it2.UpstreamPrice != 0.08 {
		t.Errorf("上游快照未更新: mode=%s price=%v（应 paid/0.08）", it2.UpstreamPricing, it2.UpstreamPrice)
	}

	it3, err := s.GetInterface("tfree")
	if err != nil {
		t.Fatal(err)
	}
	if it3.PricingMode != "paid" || it3.Price != 0.9 {
		t.Errorf("上游免费时不应回改本地设置: mode=%s price=%v（应保留 paid/0.9）", it3.PricingMode, it3.Price)
	}

	it4, err := s.GetInterface("tfreebill")
	if err != nil {
		t.Fatal(err)
	}
	if it4.PricingMode != "free" {
		t.Errorf("旧版本误开的免费接口计费未纠正: mode=%s（应 free）", it4.PricingMode)
	}

	// 自动开启提醒应出现在 warnings 里
	found := false
	repaired := false
	for _, w := range warns2 {
		if strings.Contains(w, "tpaid") && strings.Contains(w, "自动开启") {
			found = true
		}
		if strings.Contains(w, "tfreebill") && strings.Contains(w, "自动关闭") {
			repaired = true
		}
	}
	if !found {
		t.Errorf("warnings 缺少自动开启提醒: %v", warns2)
	}
	if !repaired {
		t.Errorf("warnings 缺少误开计费纠正提醒: %v", warns2)
	}
}

// 上游免费 → 收费：接口自动下线；管理员手动恢复后不被反复下线；上游恢复免费后自动回上线。
func TestSyncAutoOfflineOnUpstreamPaid(t *testing.T) {
	var mu sync.Mutex
	price := 0.0
	label := "免费"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		p, l := price, label
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"code":0,"data":{"items":[
			{"apiCode":"tshift","name":"会变收费的接口","status":1,"price":`+
			strconv.FormatFloat(p, 'f', -1, 64)+`,"priceLabel":"`+l+`","billingEnabled":0,"callCount":1}
		]}}`)
	}))
	defer srv.Close()

	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.db.Exec(`DELETE FROM interfaces`); err != nil {
		t.Fatal(err)
	}

	if _, err := s.SyncFromMarket(srv.URL); err != nil {
		t.Fatal(err)
	}
	it, err := s.GetInterface("tshift")
	if err != nil {
		t.Fatal(err)
	}
	if it.Status != "online" || it.AutoOffline {
		t.Fatalf("首次免费同步应上线: status=%s auto=%v", it.Status, it.AutoOffline)
	}
	// 管理员确认适配后，后续同步不应丢失该标记
	if err := s.PatchInterface(it.ID, map[string]any{"adapted": true}); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	price = 0.02
	label = "0.02元/次"
	mu.Unlock()
	res, err := s.SyncFromMarket(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	it, _ = s.GetInterface("tshift")
	if it.Status != "offline" || !it.AutoOffline {
		t.Fatalf("上游转收费后应自动下线: status=%s auto=%v", it.Status, it.AutoOffline)
	}
	if !it.Adapted {
		t.Errorf("上游同步不应覆盖管理员设置的 adapted")
	}
	if len(res.Offlined) != 1 || res.Offlined[0] != "tshift" {
		t.Errorf("offlined=%v", res.Offlined)
	}

	// 管理员手动恢复上线：清除自动下线标记，后续同步尊重该决定
	if err := s.PatchInterface(it.ID, map[string]any{"status": "online"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SyncFromMarket(srv.URL); err != nil {
		t.Fatal(err)
	}
	it, _ = s.GetInterface("tshift")
	if it.Status != "online" || it.AutoOffline {
		t.Fatalf("管理员手动上线后不应被定时同步再次下线: status=%s auto=%v", it.Status, it.AutoOffline)
	}

	// 上游恢复免费：接口恢复正常且清除自动下线标记
	mu.Lock()
	price = 0
	label = "免费"
	mu.Unlock()
	if _, err := s.SyncFromMarket(srv.URL); err != nil {
		t.Fatal(err)
	}
	it, _ = s.GetInterface("tshift")
	if it.Status != "online" || it.AutoOffline {
		t.Fatalf("上游恢复免费后应保持上线: status=%s auto=%v", it.Status, it.AutoOffline)
	}
}

// 上游下架：本地记录删除；本地能力保留；重新上架后重新接入。
func TestSyncRemovesUpstreamRemovedInterfaces(t *testing.T) {
	var mu sync.Mutex
	removed := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gone := removed
		mu.Unlock()
		items := `{"apiCode":"tkeep","name":"保留接口","status":1,"price":0,"priceLabel":"免费","billingEnabled":0,"callCount":1}`
		if !gone {
			items += `,{"apiCode":"tgone","name":"会被下架的接口","status":1,"price":0,"priceLabel":"免费","billingEnabled":0,"callCount":2}`
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"code":0,"data":{"items":[`+items+`]}}`)
	}))
	defer srv.Close()

	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.db.Exec(`DELETE FROM interfaces`); err != nil {
		t.Fatal(err)
	}

	// 本地能力不应被上游清单影响。
	local, err := s.SaveInterface(Interface{
		Slug: "tlocal", Name: "本地能力", Category: "data", Method: "GET",
		Path: "/v1/tlocal", Status: "online", PricingMode: "free", IsLocal: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.SyncFromMarket(srv.URL); err != nil {
		t.Fatal(err)
	}
	if it, _ := s.GetInterface("tgone"); it.Status != "online" || it.AutoOffline {
		t.Fatalf("首次同步 tgone 应在线: status=%s auto=%v", it.Status, it.AutoOffline)
	}

	mu.Lock()
	removed = true
	mu.Unlock()
	res, err := s.SyncFromMarket(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetInterface("tgone"); err == nil {
		t.Fatal("上游下架后本地记录应被删除")
	}
	if len(res.Removed) != 1 || res.Removed[0] != "tgone" {
		t.Fatalf("removed=%v, want [tgone]", res.Removed)
	}
	if len(res.Offlined) != 0 {
		t.Fatalf("offlined=%v, want empty", res.Offlined)
	}
	if it, _ := s.GetInterface("tkeep"); it.Status != "online" {
		t.Fatalf("仍在上游的接口应保持在线: status=%s", it.Status)
	}
	if it, _ := s.GetInterface(local.Slug); it.Status != "online" || !it.IsLocal {
		t.Fatalf("本地能力不应被删除: status=%s local=%v", it.Status, it.IsLocal)
	}

	// 上游重新上架：重新创建并上线。
	mu.Lock()
	removed = false
	mu.Unlock()
	if _, err := s.SyncFromMarket(srv.URL); err != nil {
		t.Fatal(err)
	}
	it, err := s.GetInterface("tgone")
	if err != nil {
		t.Fatal(err)
	}
	if it.Status != "online" || it.AutoOffline {
		t.Fatalf("上游重新上架后应重新上线: status=%s auto=%v", it.Status, it.AutoOffline)
	}
}
