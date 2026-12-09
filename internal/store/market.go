package store

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 上游字段类型不稳定（数字/字符串混用），统一用宽松类型接收
type flexInt int64

func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "" || s == "null" || s == "false" {
		*f = 0
		return nil
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		*f = 0
		return nil
	}
	*f = flexInt(n)
	return nil
}

type flexFloat float64

func (f *flexFloat) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		*f = 0
		return nil
	}
	*f = flexFloat(n)
	return nil
}

type flexStr string

func (f *flexStr) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" {
		*f = ""
		return nil
	}
	s = strings.Trim(s, `"`)
	*f = flexStr(s)
	return nil
}

// 上游接口市场：/system-api/market/apis 是公开的接口清单，
// 每条记录带 gatewayPath、请求参数、响应示例、计费与 QPS 限制，
// 足够直接生成本站的接口目录。

type marketParam struct {
	Name         string `json:"name"`
	Type         string `json:"type"`
	Location     string `json:"location"`
	Required     bool   `json:"required"`
	Description  string `json:"description"`
	Placeholder  string `json:"placeholder"`
	ExampleValue string `json:"exampleValue"`
}

type marketAPI struct {
	ID                 flexStr         `json:"id"`
	APICode            string          `json:"apiCode"`
	Name               string          `json:"name"`
	Description        string          `json:"description"`
	Remark             string          `json:"remark"`
	RequestMethod      string          `json:"requestMethod"`
	GatewayPath        string          `json:"gatewayPath"`
	GatewayURLTemplate string          `json:"gatewayUrlTemplate"`
	DocSummary         string          `json:"docSummary"`
	DocNotice          string          `json:"docNotice"`
	DocRequestParams   json.RawMessage `json:"docRequestParams"`
	DocResponseExample json.RawMessage `json:"docResponseExample"`
	Price              flexFloat       `json:"price"`
	PriceLabel         string          `json:"priceLabel"`
	BillingEnabled     flexInt         `json:"billingEnabled"`
	Status             flexInt         `json:"status"`
	CallCount          flexInt         `json:"callCount"`
	QPSLimit           flexInt         `json:"qpsLimit"`
	IsTop              flexInt         `json:"isTop"`
	IsFeatured         flexInt         `json:"isFeatured"`
	ResponseType       string          `json:"responseType"`
}

// paramDefaultOverrides 同步时对个别参数默认值做本地覆盖：
// 上游示例值带假链接（如 /video/1234567890123456789）会在前台表单里预填出来，
// 这里换成真实可解析的演示作品，避免用户一进来就 404。
var paramDefaultOverrides = map[string]map[string]string{
	"dytj": {
		"url":      "https://www.douyin.com/video/7699804945230384411",
		"id":       "7699804945230384411",
		"aweme_id": "7699804945230384411",
		"item_id":  "7699804945230384411",
	},
}

// decodeLoose 兼容「字段是 JSON 文本」与「字段已是对象/数组」两种形态
func decodeLoose(raw json.RawMessage, dst any) error {
	if len(raw) == 0 {
		return fmt.Errorf("empty")
	}
	if err := json.Unmarshal(raw, dst); err == nil {
		return nil
	}
	var str string
	if err := json.Unmarshal(raw, &str); err != nil {
		return err
	}
	str = strings.TrimSpace(str)
	if str == "" || str == "null" {
		return fmt.Errorf("empty")
	}
	return json.Unmarshal([]byte(str), dst)
}

type marketResp struct {
	Code int `json:"code"`
	Data struct {
		Items []marketAPI `json:"items"`
		Total int         `json:"total"`
	} `json:"data"`
}

// MarketSyncResult 一次上游同步的结果摘要，供后台提示与定时任务记录。
type MarketSyncResult struct {
	Synced        int      `json:"synced"`
	NewInterfaces []string `json:"newInterfaces,omitempty"`
	Offlined      []string `json:"offlined,omitempty"`
	Warnings      []string `json:"warnings,omitempty"`
}

// 接口分组：按 apiCode 归类，未知的归入「其他解析」
func categoryOf(code string) (slug, name string) {
	switch code {
	case "dytj":
		return "data", "数据分析"
	case "domailcx", "bbhj":
		return "tool", "实用工具"
	default:
		return "parse", "视频解析"
	}
}

// SyncFromMarket 从上游拉取接口清单并写入本地库。
// base 形如 https://upstream.example.com（不含末尾斜杠）。
// 返回同步的接口数量；已存在的按 apiCode 覆盖，不删除本地独有条目。
func (s *Store) SyncFromMarket(base string) (MarketSyncResult, error) {
	res := MarketSyncResult{}
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return res, fmt.Errorf("未配置上游地址")
	}
	url := base + "/system-api/market/apis"
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return res, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ClearFrame-Sync/1.0")

	client := &http.Client{
		Timeout: 25 * time.Second,
		Transport: &http.Transport{
			Proxy:               nil,
			DialContext:         (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout: 15 * time.Second,
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return res, fmt.Errorf("请求上游失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return res, fmt.Errorf("上游返回 %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return res, err
	}
	var mr marketResp
	if err := json.Unmarshal(raw, &mr); err != nil {
		return res, fmt.Errorf("解析上游响应失败: %w", err)
	}
	if mr.Code != 0 || len(mr.Data.Items) == 0 {
		return res, fmt.Errorf("上游未返回接口清单（code=%d）", mr.Code)
	}

	// 保证分类存在
	for _, c := range []Category{
		{Slug: "parse", Name: "视频解析", Icon: "video", Sort: 10},
		{Slug: "data", Name: "数据分析", Icon: "gauge", Sort: 20},
		{Slug: "tool", Name: "实用工具", Icon: "tool", Sort: 30},
	} {
		if _, err := s.UpsertCategory(c); err != nil {
			return res, err
		}
	}

	items := mr.Data.Items
	// 按调用量排序，热门的排前面
	sort.SliceStable(items, func(i, j int) bool { return items[i].CallCount > items[j].CallCount })
	maxCalls := int64(1)
	for _, it := range items {
		if int64(it.CallCount) > maxCalls {
			maxCalls = int64(it.CallCount)
		}
	}

	now := time.Now().Unix()
	tx, err := s.db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()

	warnings := []string{}
	seen := map[string]bool{}
	n := 0
	for idx, it := range items {
		code := strings.TrimSpace(it.APICode)
		if code == "" {
			continue
		}
		seen[code] = true
		catSlug, _ := categoryOf(code)

		// 参数
		params := []Param{}
		if len(it.DocRequestParams) > 0 {
			var mp []marketParam
			if err := decodeLoose(it.DocRequestParams, &mp); err == nil {
				for _, p := range mp {
					if p.Name == "" {
						continue
					}
					desc := p.Description
					if desc == "" {
						desc = p.Placeholder
					}
					def := ""
					if p.ExampleValue != "" {
						def = p.ExampleValue
					}
					// 本地默认值覆盖：上游示例值里带假链接/占位 ID 的，用可用的演示值替代
					if ov, ok := paramDefaultOverrides[code]; ok {
						if v, ok := ov[p.Name]; ok {
							def = v
						}
					}
					params = append(params, Param{
						Name: p.Name, Type: p.Type, Required: p.Required,
						Default: def, Desc: desc,
					})
				}
			} else {
				warnings = append(warnings, code+": 参数解析失败")
			}
		}

		// 请求示例：GET 用 query 串，POST 用 JSON body
		method := strings.ToUpper(strings.TrimSpace(it.RequestMethod))
		switch method {
		case "GET_POST", "POST_GET", "ALL":
			method = "GET"
		case "":
			method = "GET"
		}
		bodyExample := buildParamExample(method, params)
		if bodyExample == "" {
			bodyExample = ""
		}

		respExample := ""
		if len(it.DocResponseExample) > 0 {
			var v any
			if err := decodeLoose(it.DocResponseExample, &v); err == nil {
				if b, err := json.MarshalIndent(v, "", "  "); err == nil {
					respExample = string(b)
					if len(respExample) > 6000 {
						respExample = respExample[:6000] + "\n…（示例过长已截断）"
					}
				}
			}
		}

		desc := strings.TrimSpace(it.DocSummary)
		if desc == "" {
			desc = strings.TrimSpace(it.Description)
		}
		if notice := strings.TrimSpace(it.DocNotice); notice != "" {
			desc += "\n\n" + notice
		}

		status := "online"
		if it.Status != 1 {
			status = "offline"
		}
		// 上游计费状态快照：billingEnabled=1 只代表接入了计费系统，
		// 上游会给部分免费接口也返回 1；明确写“免费/Free”时不能判成收费。
		// price>0 才是明码标价；billingEnabled=1 且没有免费标识时按按量计费处理。
		// 只写 upstream_pricing/price/price_unit，不覆盖本地计费设置
		upPricing := "free"
		if float64(it.Price) > 0 || (it.BillingEnabled == 1 && !isFreePriceLabel(it.PriceLabel)) {
			upPricing = "paid"
		}
		upUnit := "次"
		// 从上游价格说明推导计价单位（如 "0.01元/次" → "次"）
		if lab := strings.TrimSpace(it.PriceLabel); lab != "" {
			if i := strings.Index(lab, "/"); i >= 0 && i+1 < len(lab) {
				upUnit = strings.TrimSpace(lab[i+1:])
			}
		}

		upPath := strings.TrimSpace(it.GatewayPath)
		if upPath == "" {
			upPath = strings.TrimSpace(it.GatewayURLTemplate)
		}
		if upPath == "" {
			upPath = "/api/" + code
		}

		popularity := int(int64(it.CallCount) * 1000 / maxCalls)
		tags := []string{"去水印"}
		if it.IsFeatured == 1 {
			tags = append(tags, "精选")
		}
		if it.IsTop == 1 {
			tags = append(tags, "热门")
		}
		// 免费/收费不再写进 tags：计费状态由本地 pricing_mode 与 upstream_pricing 表达，
		// 这里顺带清理老版本同步写入的同类标签
		clean := tags[:0]
		for _, t := range tags {
			if t == "免费" || t == "收费" {
				continue
			}
			clean = append(clean, t)
		}
		tags = clean

		paramsJSON, _ := json.Marshal(params)

		// 检测已有记录，用于「上游转收费 → 自动下线 / 本地计费联动」提醒，
		// 以及修正旧版本把 billingEnabled=1 误判成收费后自动打开的本地计费。
		var existMode, existUpMode, existStatus string
		var existPrice, existUpPrice float64
		var existAutoOffline, existLocal int
		hasExist := false
		if e := tx.QueryRow(`SELECT pricing_mode, price, upstream_pricing, upstream_price, status, auto_offline, is_local
			FROM interfaces WHERE slug = ?`, code).Scan(&existMode, &existPrice, &existUpMode, &existUpPrice,
			&existStatus, &existAutoOffline, &existLocal); e == nil {
			hasExist = true
		}
		// 本地能力不参与上游同步，也不因上游清单变化被改写。
		if hasExist && existLocal != 0 {
			continue
		}
		repairFree := hasExist && upPricing == "free" && existMode == "paid" &&
			existPrice <= 0 && existUpMode == "paid" && existUpPrice <= 0
		if repairFree {
			warnings = append(warnings, fmt.Sprintf("%s: 上游计费状态为免费，本地误开的计费已自动关闭", code))
		}

		// 上游转收费的处理：
		// - 新接口首次发现上游就收费：直接下线，并保留「未适配」状态
		// - 已有接口从免费/未同步变为收费：自动下线并标记 auto_offline
		// - 管理员手动恢复上线时 PatchInterface 会清掉 auto_offline，后续同步不会反复强制下线
		autoOffline := 0
		if !hasExist {
			res.NewInterfaces = append(res.NewInterfaces, code)
			if upPricing == "paid" {
				status = "offline"
				autoOffline = 1
				res.Offlined = append(res.Offlined, code)
				warnings = append(warnings, fmt.Sprintf("%s: 新接口上游为收费能力，已自动下线并标记为未适配", code))
			}
		} else if upPricing == "paid" {
			switch {
			case existUpMode != "paid":
				status = "offline"
				autoOffline = 1
				res.Offlined = append(res.Offlined, code)
				warnings = append(warnings, fmt.Sprintf("%s: 上游已转为收费，接口已自动下线", code))
			case existAutoOffline != 0:
				status = "offline"
				autoOffline = 1
			case existStatus != "online":
				// 管理员已手动下线或设为维护，保留当前状态
				status = existStatus
			default:
				// 管理员手动恢复上线，尊重人工判断
				status = "online"
			}
		} else {
			if existAutoOffline != 0 {
				if status == "online" {
					warnings = append(warnings, fmt.Sprintf("%s: 上游已恢复免费，接口已自动恢复上线", code))
				}
				autoOffline = 0
			}
		}

		// 写入规则：
		// - 新记录：本地计费字段用上游状态初始化（尚无本地设置）
		// - 已有记录：upstream_* 快照始终更新；本地计费仅在上游收费时自动开启
		//   （上游 price>0 时连同单价/单位一起同步，=0 时只开计费、保留本地单价）
		// - 上游免费时不回改本地设置（管理员可以继续对免费上游自行定价）
		if hasExist && existMode != "paid" && upPricing == "paid" {
			if float64(it.Price) > 0 {
				warnings = append(warnings, fmt.Sprintf("%s: 检测到上游已收费，本地计费已自动开启（¥%s/%s）",
					code, trimZeros(float64(it.Price)), upUnit))
			} else {
				warnings = append(warnings, fmt.Sprintf("%s: 检测到上游已收费，本地计费已自动开启", code))
			}
		}

		_, err := tx.Exec(`INSERT INTO interfaces(slug, name, category, method, path, upstream_path,
			upstream_method, summary, description, params, body_example, response_example,
			pricing_mode, price, price_unit, upstream_pricing, upstream_price, upstream_price_unit,
			free_quota, requires_login, status, latency_ms,
			popularity, tags, sort, first_seen_at, adapted, auto_offline, is_local, created_at, updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(slug) DO UPDATE SET
				name=excluded.name, category=excluded.category, method=excluded.method,
				path=excluded.path, upstream_path=excluded.upstream_path,
				summary=excluded.summary, description=excluded.description,
				params=excluded.params, body_example=excluded.body_example,
				response_example=excluded.response_example,
				upstream_pricing=excluded.upstream_pricing, upstream_price=excluded.upstream_price,
				upstream_price_unit=excluded.upstream_price_unit,
				pricing_mode=CASE
					WHEN excluded.upstream_pricing='paid' THEN 'paid'
					WHEN excluded.upstream_pricing='free'
						AND interfaces.pricing_mode='paid' AND interfaces.price<=0
						AND interfaces.upstream_pricing='paid' AND interfaces.upstream_price<=0 THEN 'free'
					ELSE interfaces.pricing_mode END,
				price=CASE WHEN excluded.upstream_pricing='paid' AND excluded.upstream_price>0
					THEN excluded.upstream_price ELSE interfaces.price END,
				price_unit=CASE WHEN excluded.upstream_pricing='paid' AND excluded.upstream_price>0
					THEN excluded.upstream_price_unit ELSE interfaces.price_unit END,
				status=excluded.status, auto_offline=excluded.auto_offline,
				popularity=excluded.popularity,
				tags=excluded.tags, sort=excluded.sort, updated_at=excluded.updated_at`,
			code, it.Name, catSlug, method, "/v1/"+code, upPath,
			method, firstLine(it.Description, it.DocSummary), desc, string(paramsJSON),
			bodyExample, respExample, upPricing, float64(it.Price), upUnit,
			upPricing, float64(it.Price), upUnit, 0, 0, status, 0,
			popularity, strings.Join(tags, ","), (idx+1)*10, now, 0, autoOffline, 0, now, now)
		if err != nil {
			return res, fmt.Errorf("写入 %s 失败: %w", code, err)
		}
		n++
	}

	// 上游已下架的接口自动下线：只动非本地能力，已经手动下线的保持原状。
	// auto_offline 置 1，后续上游重新上架且免费时会被同步逻辑自动恢复上线。
	rows, err := tx.Query(`SELECT slug FROM interfaces WHERE is_local = 0 AND status != 'offline'`)
	if err != nil {
		return res, err
	}
	removed := []string{}
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			rows.Close()
			return res, err
		}
		if !seen[slug] {
			removed = append(removed, slug)
		}
	}
	rows.Close()
	for _, slug := range removed {
		if _, err := tx.Exec(`UPDATE interfaces SET status = 'offline', auto_offline = 1, updated_at = ? WHERE slug = ?`,
			now, slug); err != nil {
			return res, err
		}
		res.Offlined = append(res.Offlined, slug)
		warnings = append(warnings, fmt.Sprintf("%s: 上游已下架，接口已自动下线", slug))
	}

	if err := tx.Commit(); err != nil {
		res.Synced = n
		res.Warnings = warnings
		return res, err
	}
	res.Synced = n
	res.Warnings = warnings
	return res, nil
}

// buildParamExample 依据参数表生成请求示例
func buildParamExample(method string, params []Param) string {
	if len(params) == 0 {
		return ""
	}
	if method == "POST" {
		obj := map[string]any{}
		keys := []string{}
		for _, p := range params {
			if !p.Required {
				continue
			}
			keys = append(keys, p.Name)
			obj[p.Name] = p.Default
			if obj[p.Name] == "" {
				obj[p.Name] = "string"
			}
		}
		if len(obj) == 0 {
			return ""
		}
		sort.Strings(keys)
		b, _ := json.MarshalIndent(obj, "", "  ")
		return string(b)
	}
	// GET：拼 query
	parts := []string{}
	for _, p := range params {
		if !p.Required {
			continue
		}
		v := p.Default
		if v == "" {
			v = "value"
		}
		parts = append(parts, p.Name+"="+v)
	}
	return strings.Join(parts, "&")
}

func firstLine(a, b string) string {
	s := strings.TrimSpace(a)
	if s == "" {
		s = strings.TrimSpace(b)
	}
	if i := strings.IndexAny(s, "\n。；;"); i > 0 {
		s = s[:i]
	}
	if len([]rune(s)) > 60 {
		s = string([]rune(s)[:60])
	}
	return s
}

// isFreePriceLabel 识别上游价格说明里的免费标识。
// 上游市场会给部分免费接口返回 billingEnabled=1，但 price=0 且 priceLabel=免费；
// 这种情况不能当收费接口处理。
func isFreePriceLabel(label string) bool {
	s := strings.ToLower(strings.TrimSpace(label))
	return strings.Contains(s, "免费") || s == "free"
}

// trimZeros 去掉浮点数多余的 0（0.050 → 0.05，用于提示文案）
func trimZeros(f float64) string {
	s := strconv.FormatFloat(f, 'f', -1, 64)
	return s
}
