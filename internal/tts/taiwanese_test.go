package tts

import (
	"strings"
	"testing"
)

// 用户实测的两段文案：先 OpenCC 转台湾繁体，再做台语词改写。
func TestToTaiwaneseMazu(t *testing.T) {
	in := "天下妈祖，祖在湄洲。湄洲岛是妈祖的故乡，妈祖的信仰传遍五洲，全世界的信众超过三亿人，每年朝圣的人很多，祈求大家平安顺遂、风调雨顺。"
	got := ToTaiwanese(ToTraditionalChinese(in))
	for _, want := range []string{"真濟", "保庇大家平安順遂", "風調雨順"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	for _, bad := range []string{"很多", "祈求"} {
		if strings.Contains(got, bad) {
			t.Errorf("unexpected %q in %q", bad, got)
		}
	}
}

func TestToTaiwaneseMazuPort(t *testing.T) {
	in := "贤良港天后祖祠坐落在福建莆田湄洲湾边的港里村，这里是妈祖林默的诞生地。祖祠始建于宋代，清代重修，依山面海、古朴庄重，正殿供奉妈祖及其父母的塑像。千年香火不绝，海内外的信众络绎前来，这里也因此成为妈祖信仰重要的发祥地及朝圣之地。"
	got := ToTaiwanese(ToTraditionalChinese(in))
	wants := []string{
		"遮是媽祖林默出世的地方",
		"祖祠佇宋代",
		"清代閣再重修",
		"媽祖佮伊爸母",
		"千年來香火不斷",
		"一直來遮",
		"遮嘛因此成做",
		"發祥地佮朝聖之地",
	}
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	for _, bad := range []string{"這裡", "誕生", "始建於", "絡繹前來", "及其父母", "很多"} {
		if strings.Contains(got, bad) {
			t.Errorf("unexpected %q in %q", bad, got)
		}
	}
}

// 保护词不能被单字替换拆坏。
func TestToTaiwaneseProtected(t *testing.T) {
	cases := []struct{ in, want string }{
		{"和平與發展", "和平佮發展"},
		{"也許他也會來", "也許他嘛會來"},
		{"參與以及合作", "參與佮合作"},
		{"埃及及及時", "埃及佮及時"},
		{"", ""},
		{"hello 123", "hello 123"},
	}
	for _, c := range cases {
		if got := ToTaiwanese(c.in); got != c.want {
			t.Errorf("ToTaiwanese(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
