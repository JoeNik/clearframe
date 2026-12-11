package tts

import "testing"

// 期望值依据 OpenCC ST 词典 + TW 字形的贪心最长匹配行为逐一核定。
// 词组消歧示例：皇后（自映射锁）、头发→頭髮、台湾台风（「台湾台」词条优先）。
func TestToTraditionalChinese(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"你好，今天天气真好", "你好，今天天氣真好"},
		{"hello 世界 123！", "hello 世界 123！"}, // 非汉字原样保留
		// 一简多繁由词组消歧
		{"头发发型理发送给你", "頭髮髮型理髮送給你"},
		{"后来以后背后皇后", "後來以後背後皇后"},
		{"王后太后天后宫", "王后太后天后宮"}, // 后 的皇后义由自映射词组锁住
		{"里面这里面条干净干燥", "裡面這裡麵條乾淨乾燥"},
		{"手表表达钟表时钟", "手錶表達鐘錶時鐘"},
		{"系统关系联系游戏旅游", "系統關係聯繫遊戲旅遊"},
		{"什么怎么这么台湾台风", "什麼怎麼這麼臺灣台風"}, // 「台湾台」3字词条优先于「台湾」+「台风」拆分（OpenCC 贪心行为）
		// 台标字形：裏→裡、爲→為、衆→眾
		{"港里村成为信众", "港裡村成為信眾"},
		// 词典明确选择樑 的词条
		{"石梁桥梁", "石樑橋樑"},
		// 用户实测样本（妈祖文案）
		{"贤良港天后祖祠坐落在福建莆田湄洲湾畔的港里村，这里是妈祖林默的诞生地。祖祠始建于宋代，清代重修，依山面海、古朴庄重，正殿供奉妈祖及其父母的塑像。千年香火不绝，海内外信众络绎前来寻根谒祖，这里也因此成为妈祖信仰的重要发祥地和朝圣之地。",
			"賢良港天后祖祠坐落在福建莆田湄洲灣畔的港裡村，這裡是媽祖林默的誕生地。祖祠始建於宋代，清代重修，依山面海、古樸莊重，正殿供奉媽祖及其父母的塑像。千年香火不絕，海內外信眾絡繹前來尋根謁祖，這裡也因此成為媽祖信仰的重要發祥地和朝聖之地。"},
		// 标签内也转（FishAudio 标签本身是英文时不影响）
		{"[轻笑](温柔)标签保留", "[輕笑](溫柔)標籤保留"},
	}
	for _, c := range cases {
		if got := ToTraditionalChinese(c.in); got != c.want {
			t.Errorf("ToTraditionalChinese(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// 词组扫描兜底：石梁 的首字「石」不在单字表，全靠词组命中。
func TestToTraditionalChinesePhraseOnly(t *testing.T) {
	if got := ToTraditionalChinese("石梁"); got != "石樑" {
		t.Errorf("石梁 -> %q, want 石樑", got)
	}
	if got := ToTraditionalChinese("一座石梁桥"); got != "一座石樑橋" {
		t.Errorf("一座石梁桥 -> %q", got)
	}
}

// 纯 ASCII / 数字不做任何处理，直接返回原串。
func TestToTraditionalChinesePassthrough(t *testing.T) {
	for _, s := range []string{"hello world", "123", "OK! [laugh]", "　"} {
		if got := ToTraditionalChinese(s); got != s {
			t.Errorf("ToTraditionalChinese(%q) = %q, want unchanged", s, got)
		}
	}
}
