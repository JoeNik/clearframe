package store

import (
	"fmt"
	"strings"
)

// AI 标签增强支持的三类供应商协议。
const (
	EnhanceFormatOpenAIChat      = "openai_chat"
	EnhanceFormatOpenAIResponses = "openai_responses"
	EnhanceFormatAnthropic       = "anthropic_messages"
)

// DefaultFishEnhancePrompt FishAudio S3 Pro / Drama 3 的标签编辑提示词。
// 提示词以冒号收尾，调用时会把待处理台词直接追加在末尾。
const DefaultFishEnhancePrompt = `你是一位专业的有声剧配音导演，精通 Fish Audio（S3 Pro / Drama 3）的语音表演标签语法。 你的任务是：根据我提供的一句台词（如有上下文或场景说明则一并参考），直接生成可直接送入 TTS 合成的完整表演文本。

一、核心语法与硬性约束
原文零改动：必须逐字、逐标点完整保留原始台词，严禁增删任何文字、空格，严禁修改标点（如不能把“……”改为“…”），严禁臆造音效词（如“啪”“叮”等）。
两种控制标签：
方括号指导 [...]：用简短自然的中文描述可直接听见的声音质感、情绪、气息与语气。
尖括号局部标签（仅限以下 7 种，必须成对闭合，只包裹需要变化的局部词句）：
<whisper>（耳语/气声）、<soft>（轻柔/放轻）、<slow>（放慢/拉长）、<fast>（加快/急促）、<emphasis>（强调）、<stress>（重读关键字）、<forceful>（用力/果断）。
支持局部标签组合嵌套，例如：<slow><soft>不要……</soft></slow>。
禁写非听觉信息：方括号内只写声音听起来的样子，禁止写剧情前因、人物关系、心理分析、说话目的或肢体动作（例如不要写“[因为被吓到想求饶]”，而要改写为“[惊惧未消、声音发颤]”）。
方括号与局部标签交替配合：整句演绎应将 [声音指导] 与 <局部标签> 交替搭配使用，不要通篇只写方括号而完全不使用尖括号局部标签。方括号负责定下整体或分段的气息、情绪与音色基调，尖括号负责精准落到具体字词上的重音、快慢或轻声变化（自然重音落在一两个关键实词上，避免整句无差别套用 <emphasis> 或 <stress>）。
平淡句不强加：如果台词本身平淡自然、无需特殊演绎，可只保留一句简洁的句首指导，或直接返回原文。
二、情绪与高表现力演绎规则（含娇媚/亲密特化）
声音具象化：结合语境写出听得见的气息与质感，避免“害羞”“紧张”“开心”等空泛标签。
常规/转折对白：情绪一致时只在句首写 [声音指导]；句中情绪明显转折时，在转折处分段插入新的 [声音指导]，不把所有转折全塞在句首。
娇媚/亲密/暧昧/撒娇/情动/喘息类对白：优先描写气息与音色状态，例如“娇媚气声、呼吸微乱”“酥软撒娇、尾音上扬”“隐忍轻颤的低吟”“带着湿意与鼻音的轻哼”。
短句呻吟与语气词延展时长：
遇到短句呻吟、喘息、呢喃（如“唔……”“嗯……”“啊……”“不要……”等），优先使用能引导模型拉长发音和循环发声的提示词，如：重复、连续、拖长尾音、缓慢拉长、气息绵长、断续颤音。
分拍重复/递进注入（放宽单句首限制）：
当台词中出现连续语气词、省略号（……）、顿号或逗号停顿时，在每个语气词或停顿节拍前都插入独立或递进的 [声音指导]，不要合并成句首一个标签。
对拖音字词与气息间隙，积极配合 <slow> 与 <soft> / <whisper> 组合使用以拉长表现力，与方括号形成交替控制。
三、参考示例
常规情绪句：
原文：你怎么敢这么做！
输出：[又惊又怒、声音发紧]你怎么敢这么做！
情绪转折句：
原文：我原本以为你不会来了……算了，进来吧。
输出：[低落又带着一丝委屈]我原本以为你不会来了……[轻轻叹气，语气转为疲惫与妥协]算了，进来吧。
娇媚/短句气息延展句：
原文：唔……嗯……不要这样……
输出：[拖长尾音、带着气声的轻颤低吟]唔……[音调上扬、呼吸渐促的重复娇喘]嗯……[酥软无力、带着鼻音的轻声抗拒]不要这样……
四、输出要求
只输出最终的完整表演文本本身，不要输出任何解释、分析、引号或多余前后缀。

请为下面这句台词生成表演文本：`

// DefaultMimoEnhancePrompt MiMo-V2.5-TTS 的标签编辑提示词。
// MiMo 支持开头整体风格标签与句内音频标签；设计音色模型不支持音频标签。
const DefaultMimoEnhancePrompt = `你是语音合成前的标签编辑，服务 MiMo-V2.5-TTS。请在完全保留原意、事实、数字、专有名词和语言的前提下，只插入少量中文标签，让朗读更自然、更有感情。

规则：
1. 只输出处理后的完整正文，不要解释、不要标题、不要 Markdown 代码块。
2. 整体风格标签放在全文最开头，用半角圆括号，最多一组，例如 (温柔 稍慢)、(慵懒)、(东北话)。
3. 句内音频标签放在需要生效的位置，用半角圆括号，例如 (轻笑)、(叹气)、(压低声音)、(语速加快)、(停顿)。括号内必须是声音、语气、情绪或呼吸相关的内容。
4. 风格与句内标签合计要克制，每 1-2 句最多 1 个，不要每句都加。
5. 不要改写字句，不扩写、不缩写、不总结、不翻译；只插入标签和必要的标点调整。
6. 中文正文使用中文标签，英文正文使用英文标签；不要混用方括号标签。`

const (
	defaultEnhanceTimeoutSec  = 30
	defaultEnhanceMaxTokens   = 4096
	defaultEnhanceTemperature = 0.4
)

func defaultEnhanceProvider() TTSAIProvider {
	return TTSAIProvider{
		Format:      EnhanceFormatOpenAIChat,
		TimeoutSec:  defaultEnhanceTimeoutSec,
		MaxTokens:   defaultEnhanceMaxTokens,
		Temperature: defaultEnhanceTemperature,
	}
}

func normalizeEnhanceProvider(p *TTSAIProvider, index int, seen map[string]bool) {
	if p == nil {
		return
	}
	def := defaultEnhanceProvider()
	p.ID = strings.TrimSpace(p.ID)
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		p.Name = fmt.Sprintf("AI 供应商 %d", index+1)
	}
	p.Format = strings.ToLower(strings.TrimSpace(p.Format))
	switch p.Format {
	case EnhanceFormatOpenAIChat, EnhanceFormatOpenAIResponses, EnhanceFormatAnthropic:
	default:
		p.Format = def.Format
	}
	p.BaseURL = strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	p.APIKey = strings.TrimSpace(p.APIKey)
	p.Model = strings.TrimSpace(p.Model)
	if p.TimeoutSec <= 0 {
		p.TimeoutSec = def.TimeoutSec
	}
	if p.TimeoutSec > 120 {
		p.TimeoutSec = 120
	}
	if p.MaxTokens <= 0 || p.MaxTokens < 64 {
		p.MaxTokens = def.MaxTokens
	}
	if p.MaxTokens > 32000 {
		p.MaxTokens = 32000
	}
	if p.Temperature <= 0 {
		p.Temperature = def.Temperature
	}
	if p.Temperature > 2 {
		p.Temperature = 2
	}
	if p.ID == "" {
		p.ID = fmt.Sprintf("p%d", index+1)
	}
	if seen[p.ID] {
		base := p.ID
		for n := 2; ; n++ {
			candidate := fmt.Sprintf("%s-%d", base, n)
			if !seen[candidate] {
				p.ID = candidate
				break
			}
		}
	}
	seen[p.ID] = true
}

func hasLegacyEnhance(c *TTSEnhanceConfig) bool {
	return strings.TrimSpace(c.LegacyFormat) != "" ||
		strings.TrimSpace(c.LegacyBaseURL) != "" ||
		strings.TrimSpace(c.LegacyAPIKey) != "" ||
		strings.TrimSpace(c.LegacyModel) != "" ||
		c.LegacyTimeoutSec != 0 ||
		c.LegacyMaxTokens != 0 ||
		c.LegacyTemperature != 0
}

// Normalize 清洗、补全并约束增强配置。def 传入出厂配置，保证老配置升级后
// 立即拥有一套可用的提示词；旧版单供应商字段会迁移成 Providers 中的一项。
func (c *TTSEnhanceConfig) Normalize(def TTSEnhanceConfig) {
	if c == nil {
		return
	}
	if len(c.Providers) == 0 && hasLegacyEnhance(c) {
		c.Providers = []TTSAIProvider{{
			ID:          "default",
			Name:        "默认供应商",
			Format:      c.LegacyFormat,
			BaseURL:     c.LegacyBaseURL,
			APIKey:      c.LegacyAPIKey,
			Model:       c.LegacyModel,
			TimeoutSec:  c.LegacyTimeoutSec,
			MaxTokens:   c.LegacyMaxTokens,
			Temperature: c.LegacyTemperature,
		}}
		c.ActiveProvider = "default"
	}
	seen := make(map[string]bool, len(c.Providers))
	for i := range c.Providers {
		normalizeEnhanceProvider(&c.Providers[i], i, seen)
	}
	activeOK := false
	for _, p := range c.Providers {
		if p.ID == c.ActiveProvider {
			activeOK = true
			break
		}
	}
	if !activeOK {
		if len(c.Providers) > 0 {
			c.ActiveProvider = c.Providers[0].ID
		} else {
			c.ActiveProvider = ""
		}
	}
	c.FishPrompt = strings.TrimSpace(c.FishPrompt)
	if c.FishPrompt == "" {
		c.FishPrompt = def.FishPrompt
	}
	if c.FishPrompt == "" {
		c.FishPrompt = DefaultFishEnhancePrompt
	}
	c.MimoPrompt = strings.TrimSpace(c.MimoPrompt)
	if c.MimoPrompt == "" {
		c.MimoPrompt = def.MimoPrompt
	}
	if c.MimoPrompt == "" {
		c.MimoPrompt = DefaultMimoEnhancePrompt
	}
	c.LegacyFormat = ""
	c.LegacyBaseURL = ""
	c.LegacyAPIKey = ""
	c.LegacyModel = ""
	c.LegacyTimeoutSec = 0
	c.LegacyMaxTokens = 0
	c.LegacyTemperature = 0
}

// ActiveConfig 返回当前启用的供应商。Normalize 之后 ActiveProvider 必然有效；
// 这里仍保留首项兜底，避免运行期读到手工改坏的配置。
func (c TTSEnhanceConfig) ActiveConfig() (TTSAIProvider, bool) {
	for _, p := range c.Providers {
		if p.ID == c.ActiveProvider {
			return p, true
		}
	}
	if len(c.Providers) > 0 {
		return c.Providers[0], true
	}
	return TTSAIProvider{}, false
}

// ProviderByID 按 ID 查找供应商。
func (c TTSEnhanceConfig) ProviderByID(id string) (TTSAIProvider, bool) {
	for _, p := range c.Providers {
		if p.ID == id {
			return p, true
		}
	}
	return TTSAIProvider{}, false
}
