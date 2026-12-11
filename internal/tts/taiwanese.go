package tts

import "strings"

// 台语本地化：OpenCC 只负责字形（简→繁），这一步把普通话书面词换成台湾
// 闽南语口语词。FishAudio 的闽南语音色只有看到这些词才会往台语发音走。
// 词典按最长匹配优先；twProtected 里的常用词整体跳过，避免「和平」「也许」
// 这类词被单字替换拆坏。

var twPhrases = map[string]string{
	// —— 实测有效的核心词条（简体 + 繁体两种写法）
	"诞生地":      "出世的地方",
	"誕生地":      "出世的地方",
	"始建于":      "佇",
	"始建於":      "佇",
	"在宋代":      "佇宋代",
	"清代重修":    "清代閣再重修",
	"及其父母":    "佮伊爸母",
	"这里":       "遮",
	"這裡":       "遮",
	"很多":       "真濟",
	"络绎不绝":    "真濟",
	"絡繹不絕":    "真濟",
	"络绎前来":    "一直來遮",
	"絡繹前來":    "一直來遮",
	"祈求大家":    "保庇大家",
	"祈求":       "保庇大家",
	"以及":       "佮",
	"的誕生地":    "出世的地方",
	"的诞生地":    "出世的地方",
	"全球信众逾三亿": "全世界的信眾超過三億人",
	"全球信眾逾三億": "全世界的信眾超過三億人",
	"每年朝圣者":   "每年來朝聖的人",
	"每年朝聖者":   "每年來朝聖的人",
	"千年香火不绝":  "千年來香火不斷",
	"千年香火不絕":  "千年來香火不斷",
	"也因此成为":   "嘛因此成做",
	"也因此成為":   "嘛因此成做",

	// —— 常用书面词 → 台语口语
	"成为":  "成做",
	"成為":  "成做",
	"诞生":  "出世",
	"誕生":  "出世",
	"出生地": "出世的地方",
}

// twSingle 单字虚词。只放语义明确、不会高频误伤的。
var twSingle = map[rune]string{
	'和': "佮",
	'與': "佮",
	'与': "佮",
	'及': "佮",
	'也': "嘛",
}

// twProtected 保护词：整体原样输出，不参与单字替换。
var twProtected = map[string]bool{
	// 和
	"和平": true, "和諧": true, "和谐": true, "和尚": true, "溫和": true, "温和": true,
	"暖和": true, "柔和": true, "和好": true, "和氣": true, "和气": true, "和服": true,
	"和聲": true, "和声": true, "和弦": true, "總和": true, "总和": true, "共和": true,
	"和談": true, "和谈": true, "和解": true, "和睦": true, "和風": true, "和风": true,
	"和煦": true, "飽和": true, "饱和": true, "緩和": true, "缓和": true, "調和": true,
	"调和": true, "和麵": true, "和面": true, "和約": true, "和约": true,
	// 也
	"也許": true, "也许": true, "也好": true, "也就是": true,
	// 及 / 與
	"及其": true, "與此": true, "与此": true, "與會": true, "与会": true,
	"參與": true, "参与": true, "給與": true, "给与": true, "與否": true, "与否": true,
	"涉及": true, "普及": true, "波及": true, "危及": true, "埃及": true,
	"來不及": true, "来不及": true, "及時": true, "及时": true, "及早": true,
	"及至": true, "及格": true, "提及": true, "論及": true, "论及": true,
	"觸及": true, "触及": true, "顧及": true, "顾及": true, "不及": true,
}

// ToTaiwanese 把台湾繁体文本本地化成台语口语。
// 调用顺序建议：ToTraditionalChinese → ToTaiwanese（本函数也兼容简体写法）。
func ToTaiwanese(s string) string {
	if s == "" {
		return s
	}
	runes := []rune(s)
	var b strings.Builder
	b.Grow(len(s) + len(s)/4)
	const maxLen = 8
	for i := 0; i < len(runes); {
		matched := false
		// 1) 台语词组（最长优先）。比保护词先匹配，保证「及其父母」这类
		//    长词条不会被「及其」保护词切断。
		for n := maxLen; n >= 2; n-- {
			if i+n > len(runes) {
				continue
			}
			key := string(runes[i : i+n])
			if rep, ok := twPhrases[key]; ok {
				b.WriteString(rep)
				i += n
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		// 2) 保护词原样输出（最长优先）
		for n := maxLen; n >= 2; n-- {
			if i+n > len(runes) {
				continue
			}
			key := string(runes[i : i+n])
			if twProtected[key] {
				b.WriteString(key)
				i += n
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		// 3) 单字虚词
		if rep, ok := twSingle[runes[i]]; ok {
			b.WriteString(rep)
			i++
			continue
		}
		b.WriteRune(runes[i])
		i++
	}
	return b.String()
}
