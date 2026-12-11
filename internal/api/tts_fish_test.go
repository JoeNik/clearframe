package api

import (
	"testing"

	"jxivideo/internal/store"
)

func TestFishPresetVoicesSkipsHiddenAndKeepsKeys(t *testing.T) {
	cfg := store.TTSConfig{Fish: store.FishTTSConfig{Presets: []store.FishVoicePreset{
		{Name: "可见一", RefID: "a", Desc: "官网介绍"},
		{Name: "隐藏的", RefID: "b", Hidden: true},
		{Name: "可见二", RefID: "c"},
	}}}
	got := fishPresetVoices(cfg)
	if len(got) != 3 {
		t.Fatalf("期望默认音色 + 2 个可见预置，实际 %d 个", len(got))
	}
	if got[0].Key != "fish:preset:0" {
		t.Fatalf("默认音色 key = %q", got[0].Key)
	}
	// 隐藏项不出现，但保留原始索引，key 与后台保存的位置稳定对应
	if got[1].Key != "fish:preset:1" || got[1].Name != "可见一" {
		t.Fatalf("第一个可见预置 = %+v", got[1])
	}
	if got[1].Desc != "官网介绍" {
		t.Fatalf("预置介绍未透传: %q", got[1].Desc)
	}
	if got[2].Key != "fish:preset:3" || got[2].Name != "可见二" {
		t.Fatalf("第二个可见预置 = %+v", got[2])
	}
}

func TestFishPresetVoicesFallsBackToDefaultDesc(t *testing.T) {
	cfg := store.TTSConfig{Fish: store.FishTTSConfig{Presets: []store.FishVoicePreset{
		{Name: "无介绍", RefID: "a"},
	}}}
	got := fishPresetVoices(cfg)
	if got[1].Desc != "FishAudio 预置音色" {
		t.Fatalf("空介绍应回落到默认文案，实际 %q", got[1].Desc)
	}
}
