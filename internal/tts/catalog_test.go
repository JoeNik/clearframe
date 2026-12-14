package tts

import (
	"strings"
	"testing"
)

var fishPricingFixture = strings.ReplaceAll(`# Pricing & Rate Limits

## API Pricing

### Text-to-Speech (TTS) Models

TTS pricing is based on the size of input text, measured in millions of UTF-8 bytes.

> Try S3 Pro for free: it is the same model at \$0 under fair-use limits.

| Model Name | Price (USD) |
| - | - |
| §s3-pro§ (recommended) | \$15.00 / M UTF-8 bytes |
| §s3-pro-free§ | \$0.00 / M UTF-8 bytes |
| §drama-3§ | \$50.00 / M UTF-8 bytes |
| §s2.1-pro§ | \$15.00 / M UTF-8 bytes |
| §s2-pro§ | \$15.00 / M UTF-8 bytes |
| §s1§ (deprecated, retiring December 31, 2026) | \$15.00 / M UTF-8 bytes |

Through December 14, 2026, §drama-3§ is billed at a launch promotion price of \$10.00 / M UTF-8 bytes.

### Automatic Speech Recognition (ASR) Models

| Model Name | Price (USD) |
| - | - |
| §transcribe-2-pro§ (recommended) | \$0.16 / audio hour |

### Duplex API

| Model Name | Price (USD) |
| - | - |
| §live-3§ | \$1.00 / session hour |
`, "§", "`")

func TestParseFishPricingTable(t *testing.T) {
	models := parseFishPricingTable(fishPricingFixture)
	if len(models) != 6 {
		t.Fatalf("expected 6 TTS models, got %d: %+v", len(models), models)
	}
	byID := map[string]CatalogModel{}
	for _, m := range models {
		byID[m.ID] = m
	}
	// ASR / Duplex 表格必须被章节过滤掉。
	for _, id := range []string{"transcribe-2-pro", "live-3"} {
		if _, ok := byID[id]; ok {
			t.Fatalf("%s should not be treated as a TTS model", id)
		}
	}
	if got := byID["s3-pro"]; got.Price != "$15.00 / 百万 UTF-8 字节" || got.Note != "推荐" {
		t.Fatalf("unexpected s3-pro: %+v", got)
	}
	if got := byID["s3-pro-free"]; got.Price != "免费" || got.Note != "fair-use 限制，无延迟保障" {
		t.Fatalf("unexpected s3-pro-free: %+v", got)
	}
	if got := byID["drama-3"]; got.Price != "$50.00 / 百万 UTF-8 字节" || got.Note != "限时促销 $10，详见官网" {
		t.Fatalf("unexpected drama-3: %+v", got)
	}
	if got := byID["s1"]; !got.Deprecated || got.Note != "已弃用，2026-12-31 退役" {
		t.Fatalf("unexpected s1: %+v", got)
	}
}

func TestMimoModelPriceAndRank(t *testing.T) {
	if price, _ := mimoModelPrice("mimo-v2.5-tts"); price != "限时免费" {
		t.Fatalf("unexpected tts price: %s", price)
	}
	if price, _ := mimoModelPrice("mimo-v2.5-asr"); price != "¥0.5 / 音频小时" {
		t.Fatalf("unexpected asr price: %s", price)
	}
	if !looksLikeMimoVoiceModel("mimo-v2.5-tts") || looksLikeMimoVoiceModel("mimo-v2.5-chat") {
		t.Fatal("voice model filter is wrong")
	}
	if mimoModelRank("mimo-v2.5-tts-voiceclone") >= mimoModelRank("mimo-v2.5-tts") {
		t.Fatal("voiceclone should rank before plain tts")
	}
}
