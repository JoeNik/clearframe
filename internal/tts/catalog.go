package tts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// CatalogModel 是后台展示的在线模型条目。价格只做展示，不参与计费。
type CatalogModel struct {
	ID         string `json:"id"`
	Price      string `json:"price"`
	Note       string `json:"note,omitempty"`
	Deprecated bool   `json:"deprecated,omitempty"`
}

// ModelCatalog 是一次在线同步的结果。
type ModelCatalog struct {
	Provider string         `json:"provider"`
	Models   []CatalogModel `json:"models"`
	Source   string         `json:"source"`
	Warning  string         `json:"warning,omitempty"`
}

const fishPricingDoc = "https://docs.fish.audio/developer-guide/models-pricing/pricing-and-rate-limits.md"
const mimoPricingDoc = "https://mimo.mi.com/docs/zh-CN/price/pay-as-you-go"

var catalogHTTP = &http.Client{Timeout: 15 * time.Second}

// FetchFishModelCatalog 从 FishAudio 官方定价文档同步 TTS 模型与价格。
// FishAudio 没有公开的 TTS 模型列表 API，官方 Markdown 价格表是唯一稳定来源。
// 网络失败时回落到内置价格表，并在 Warning 里说明。
func FetchFishModelCatalog(ctx context.Context) ModelCatalog {
	out := ModelCatalog{Provider: "fish", Source: fishPricingDoc}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fishPricingDoc, nil)
	if err != nil {
		return fishFallbackCatalog("构造官方文档请求失败：" + err.Error())
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; ClearFrame/1.0)")
	req.Header.Set("Accept", "text/markdown,text/plain;q=0.9,*/*;q=0.8")
	resp, err := catalogHTTP.Do(req)
	if err != nil {
		return fishFallbackCatalog("无法访问 FishAudio 官方定价文档：" + err.Error())
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fishFallbackCatalog(fmt.Sprintf("FishAudio 官方文档返回 %d", resp.StatusCode))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return fishFallbackCatalog("读取 FishAudio 官方文档失败：" + err.Error())
	}
	models := parseFishPricingTable(string(raw))
	if len(models) == 0 {
		return fishFallbackCatalog("官方文档中没有解析到模型价格表")
	}
	out.Models = models
	return out
}

func fishFallbackCatalog(reason string) ModelCatalog {
	return ModelCatalog{
		Provider: "fish",
		Source:   fishPricingDoc,
		Warning:  reason + "，以下为内置价格（最后更新 2026-12），实际扣费以 FishAudio 官网为准。",
		Models: []CatalogModel{
			{ID: "s3-pro", Price: "$15 / 百万 UTF-8 字节", Note: "推荐"},
			{ID: "s3-pro-free", Price: "免费", Note: "fair-use 限制，无延迟保障"},
			{ID: "s2.1-pro", Price: "$15 / 百万 UTF-8 字节"},
			{ID: "s2-pro", Price: "$15 / 百万 UTF-8 字节"},
			{ID: "drama-3", Price: "$50 / 百万 UTF-8 字节", Note: "促销期 $10"},
			{ID: "s1", Price: "$15 / 百万 UTF-8 字节", Note: "已弃用，2026-12-31 退役", Deprecated: true},
		},
	}
}

// parseFishPricingTable 只解析官方文档 "Text-to-Speech (TTS) Models" 章节里的
// 两列表格（ASR、Duplex、Voice Design 也用了同样的表格，必须按章节过滤）：
// | `s3-pro` (recommended) | \$15.00 / M UTF-8 bytes |
func parseFishPricingTable(text string) []CatalogModel {
	lines := strings.Split(text, "\n")
	inTTS := false
	section := ""
	out := []CatalogModel{}
	seen := map[string]bool{}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			level := len(trimmed) - len(strings.TrimLeft(trimmed, "#"))
			title := strings.ToLower(strings.TrimSpace(trimmed[level:]))
			if level <= 3 && strings.Contains(title, "text-to-speech") {
				inTTS = true
				continue
			}
			if inTTS && level <= 3 {
				inTTS = false
			}
			continue
		}
		if !inTTS {
			continue
		}
		section += trimmed + "\n"
		if !strings.HasPrefix(trimmed, "|") {
			continue
		}
		cells := strings.Split(trimmed, "|")
		if len(cells) < 4 {
			continue
		}
		name := strings.TrimSpace(cells[1])
		price := strings.TrimSpace(cells[2])
		start := strings.Index(name, "`")
		if start < 0 || strings.Contains(price, "Price") || strings.Contains(price, "---") {
			continue
		}
		end := strings.Index(name[start+1:], "`")
		if end < 0 {
			continue
		}
		id := strings.TrimSpace(name[start+1 : start+1+end])
		if id == "" || seen[id] || strings.ContainsAny(id, " \t") {
			continue
		}
		seen[id] = true
		lowerName := strings.ToLower(name)
		deprecated := strings.Contains(lowerName, "deprecated") || strings.Contains(lowerName, "retiring")
		note := ""
		if strings.Contains(lowerName, "recommended") {
			note = "推荐"
		}
		if deprecated {
			note = "已弃用"
			if strings.Contains(lowerName, "december 31") {
				note = "已弃用，2026-12-31 退役"
			}
		}
		price = strings.ReplaceAll(price, "\\$", "$")
		price = strings.ReplaceAll(price, " / M UTF-8 bytes", " / 百万 UTF-8 字节")
		if strings.HasPrefix(price, "$0.00") {
			price = "免费"
			if strings.Contains(strings.ToLower(section), "fair-use") {
				note = "fair-use 限制，无延迟保障"
			}
		}
		out = append(out, CatalogModel{ID: id, Price: price, Note: note, Deprecated: deprecated})
	}
	// 促销说明在表格之后的段落里，等整个章节读完再补。
	if strings.Contains(strings.ToLower(section), "launch promotion price") {
		for i := range out {
			if out[i].ID == "drama-3" {
				if out[i].Note != "" {
					out[i].Note += "；"
				}
				out[i].Note += "限时促销 $10，详见官网"
			}
		}
	}
	return out
}

type mimoModelsResp struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
}

// FetchMimoModelCatalog 调用 MiMo 的 OpenAI 兼容 /models 接口。
// 该接口只返回 ID，不返回价格；价格来自官网公开定价页的已知型号。
func FetchMimoModelCatalog(ctx context.Context, baseURL, apiKey string) (ModelCatalog, error) {
	keys := SplitKeys(apiKey)
	if len(keys) == 0 {
		return ModelCatalog{}, errors.New("尚未配置 MiMo API Key")
	}
	url := strings.TrimRight(strings.TrimSpace(baseURL), "/") + "/models"
	if strings.TrimSpace(baseURL) == "" {
		return ModelCatalog{}, errors.New("尚未配置 MiMo 接口地址")
	}
	var lastErr error
	// 与合成一致：一个 Key 失败就试下一个，只把最后一个错误返回前台。
	for _, key := range keys {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return ModelCatalog{}, err
		}
		req.Header.Set("api-key", key)
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := catalogHTTP.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("请求 MiMo 模型列表失败: %w", err)
			continue
		}
		payload, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if readErr != nil {
			lastErr = errors.New("读取 MiMo 模型列表失败")
			continue
		}
		if resp.StatusCode >= 400 {
			msg := strings.TrimSpace(string(payload))
			if len(msg) > 160 {
				msg = msg[:160]
			}
			lastErr = fmt.Errorf("MiMo 模型列表返回 %d：%s", resp.StatusCode, msg)
			continue
		}
		var parsed mimoModelsResp
		if err := json.Unmarshal(payload, &parsed); err != nil {
			lastErr = errors.New("MiMo 模型列表返回了无法解析的内容")
			continue
		}
		models := make([]CatalogModel, 0, len(parsed.Data))
		for _, m := range parsed.Data {
			id := strings.TrimSpace(m.ID)
			if id == "" || !looksLikeMimoVoiceModel(id) {
				continue
			}
			price, note := mimoModelPrice(id)
			models = append(models, CatalogModel{ID: id, Price: price, Note: note})
		}
		sort.Slice(models, func(i, j int) bool {
			ri, rj := mimoModelRank(models[i].ID), mimoModelRank(models[j].ID)
			if ri != rj {
				return ri < rj
			}
			return models[i].ID < models[j].ID
		})
		return ModelCatalog{
			Provider: "mimo",
			Source:   mimoPricingDoc,
			Models:   models,
			Warning:  "MiMo 的 /models 接口只返回模型 ID，不返回价格；TTS 型号当前为限时免费，未列出的型号请以官网公告为准。",
		}, nil
	}
	if lastErr == nil {
		lastErr = errors.New("MiMo 模型列表请求失败")
	}
	return ModelCatalog{}, lastErr
}

func looksLikeMimoVoiceModel(id string) bool {
	l := strings.ToLower(id)
	return strings.Contains(l, "tts") || strings.Contains(l, "asr")
}

func mimoModelRank(id string) int {
	l := strings.ToLower(id)
	switch {
	case strings.Contains(l, "voiceclone"):
		return 0
	case strings.Contains(l, "voicedesign"):
		return 1
	case strings.HasSuffix(l, "-tts"):
		return 2
	case strings.Contains(l, "tts"):
		return 3
	default:
		return 4
	}
}

func mimoModelPrice(id string) (price, note string) {
	switch strings.ToLower(id) {
	case "mimo-v2.5-tts", "mimo-v2.5-tts-voiceclone", "mimo-v2.5-tts-voicedesign":
		return "限时免费", "官网定价页显示限时免费"
	case "mimo-v2.5-asr":
		return "¥0.5 / 音频小时", "国内按量价，海外 $0.074/小时"
	default:
		return "以官网公告为准", ""
	}
}
