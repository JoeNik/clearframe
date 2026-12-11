package tts

import "strings"

// ToTraditionalChinese 把简体文本转成台湾习惯的繁体。
// 闽南语/台语音色对繁体文本的发音更准（训练语料以繁体为主），
// 前台「转繁体」开关打开时在服务端做这一步。
//
// 两层流水线（OpenCC ST 词典 + TW 字形）：
//  1. 贪心最长匹配查词组表（最长 12 字）：词组优先于单字消歧。
//     自映射词组（皇后->皇后）锁住歧义字，防止被单字表拆开误转。
//     词组未命中则查单字表：唯一映射直接换；一对多取第一候选
//     （词典已按频率排序，如 于->於、后->後）。
//  2. 台湾字形后处理（TWVariants）：裏->裡、爲->為、衆->眾。
//     替换结果同样过一遍，保证输出是台标字形。
//
// 查不到的字原样保留，不丢字。
func ToTraditionalChinese(s string) string {
	// 预判断必须覆盖词组首字：像「石梁」这种整词才需要转的字对（石不在单字表、
	// 梁 的第一候选是它本身），单扫单字表会误判为无需转换。直接查词组表。
	runes := []rune(s)
	if !needsS2T(runes) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + len(s)/8)
	const maxPhrase = 12 // OpenCC STPhrases 最长词组长度
	for i := 0; i < len(runes); {
		// 1) 贪心最长词组
		matched := false
		for n := maxPhrase; n >= 2; n-- {
			if i+n > len(runes) {
				continue
			}
			key := string(runes[i : i+n])
			if rep, ok := s2tPhrases[key]; ok {
				b.WriteString(rep)
				i += n
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		// 单字唯一表
		r := runes[i]
		if t, ok := s2tOne[r]; ok {
			b.WriteRune(t)
			i++
			continue
		}
		// 一对多单字：第一候选
		if cand, ok := s2tMulti[r]; ok {
			first, _, _ := strings.Cut(cand, " ")
			if first != "" && first != string(r) {
				b.WriteString(first)
				i++
				continue
			}
		}
		// 原样保留
		b.WriteRune(r)
		i++
	}
	// 2) 台湾字形后处理
	return strings.Map(twVariant, b.String())
}

// needsS2T 快速判断：文本里是否存在任何简繁有别的字或词典词组，
// 没有则跳过整段转换。
func needsS2T(runes []rune) bool {
	needs := false
	for _, r := range runes {
		if _, ok := s2tOne[r]; ok {
			return true
		}
		if cand, ok := s2tMulti[r]; ok {
			// 一对多字：第一候选就是它本身（如 梁/沈）时单字层无法判断，
			// 继续扫词组（石梁->石樑）；候选不同（冲->衝）则必转。
			first, _, _ := strings.Cut(cand, " ")
			if first != string(r) {
				return true
			}
			needs = true // 至少存在一对多字，词组扫描兜底
		}
	}
	if !needs {
		return false
	}
	// 扫词组：覆盖首字不可单字转换、但整词需要转的词条（石梁、李鸿章 等）。
	const maxPhrase = 12
	for i := 0; i < len(runes); i++ {
		for n := maxPhrase; n >= 2; n-- {
			if i+n > len(runes) {
				continue
			}
			if _, ok := s2tPhrases[string(runes[i:i+n])]; ok {
				return true
			}
		}
	}
	return false
}

// twVariant 单字台湾字形替换。
func twVariant(r rune) rune {
	if t, ok := twVariants[r]; ok {
		return t
	}
	return r
}
