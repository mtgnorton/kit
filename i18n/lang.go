package i18n

// Lang 定义语言类型，使用 string 方便扩展
type Lang string

// 语言代码常量定义
// 参考: Google 支持的语言列表
const (
	LangAm   Lang = "am"    // 阿姆哈拉语
	LangAr   Lang = "ar"    // 阿拉伯语
	LangEu   Lang = "eu"    // 巴斯克语
	LangBn   Lang = "bn"    // 孟加拉语
	LangEnGB Lang = "en-GB" // 英语（英国）
	LangPtBR Lang = "pt-BR" // 葡萄牙语（巴西）
	LangBg   Lang = "bg"    // 保加利亚语
	LangCa   Lang = "ca"    // 加泰罗尼亚语
	LangChr  Lang = "chr"   // 彻罗基语
	LangHr   Lang = "hr"    // 克罗地亚语
	LangCs   Lang = "cs"    // 捷克语
	LangDa   Lang = "da"    // 丹麦语
	LangNl   Lang = "nl"    // 荷兰语
	LangEn   Lang = "en"    // 英语（美国）
	LangEt   Lang = "et"    // 爱沙尼亚语
	LangFil  Lang = "fil"   // 菲律宾语
	LangFi   Lang = "fi"    // 芬兰语
	LangFr   Lang = "fr"    // 法语
	LangDe   Lang = "de"    // 德语
	LangEl   Lang = "el"    // 希腊语
	LangGu   Lang = "gu"    // 古吉拉特语
	LangIw   Lang = "iw"    // 希伯来语
	LangHi   Lang = "hi"    // 印地语
	LangHu   Lang = "hu"    // 匈牙利语
	LangIs   Lang = "is"    // 冰岛语
	LangId   Lang = "id"    // 印度尼西亚语
	LangIt   Lang = "it"    // 意大利语
	LangJa   Lang = "ja"    // 日语
	LangKn   Lang = "kn"    // 卡纳达语
	LangKo   Lang = "ko"    // 韩语
	LangLv   Lang = "lv"    // 拉脱维亚语
	LangLt   Lang = "lt"    // 立陶宛语
	LangMs   Lang = "ms"    // 马来语
	LangMl   Lang = "ml"    // 马拉雅拉姆语
	LangMr   Lang = "mr"    // 马拉地语
	LangNo   Lang = "no"    // 挪威语
	LangPl   Lang = "pl"    // 波兰语
	LangPtPT Lang = "pt-PT" // 葡萄牙语（葡萄牙）
	LangRo   Lang = "ro"    // 罗马尼亚语
	LangRu   Lang = "ru"    // 俄语
	LangSr   Lang = "sr"    // 塞尔维亚语
	LangZhCN Lang = "zh-CN" // 中文（中国）
	LangSk   Lang = "sk"    // 斯洛伐克语
	LangSl   Lang = "sl"    // 斯洛文尼亚语
	LangEs   Lang = "es"    // 西班牙语
	LangSw   Lang = "sw"    // 斯瓦希里语
	LangSv   Lang = "sv"    // 瑞典语
	LangTa   Lang = "ta"    // 泰米尔语
	LangTe   Lang = "te"    // 泰卢固语
	LangTh   Lang = "th"    // 泰语
	LangZhTW Lang = "zh-TW" // 中文（台湾）
	LangTr   Lang = "tr"    // 土耳其语
	LangUr   Lang = "ur"    // 乌尔都语
	LangUk   Lang = "uk"    // 乌克兰语
	LangVi   Lang = "vi"    // 越南语
	LangCy   Lang = "cy"    // 威尔士语
)

// AllLanguages 返回所有支持的语言列表
var AllLanguages = []Lang{
	LangAm, LangAr, LangEu, LangBn, LangEnGB, LangPtBR, LangBg, LangCa,
	LangChr, LangHr, LangCs, LangDa, LangNl, LangEn, LangEt, LangFil,
	LangFi, LangFr, LangDe, LangEl, LangGu, LangIw, LangHi, LangHu,
	LangIs, LangId, LangIt, LangJa, LangKn, LangKo, LangLv, LangLt,
	LangMs, LangMl, LangMr, LangNo, LangPl, LangPtPT, LangRo, LangRu,
	LangSr, LangZhCN, LangSk, LangSl, LangEs, LangSw, LangSv, LangTa,
	LangTe, LangTh, LangZhTW, LangTr, LangUr, LangUk, LangVi, LangCy,
}

// LanguageNames 语言代码到中文名称的映射
var LanguageNames = map[Lang]string{
	LangAm:   "阿姆哈拉语",
	LangAr:   "阿拉伯语",
	LangEu:   "巴斯克语",
	LangBn:   "孟加拉语",
	LangEnGB: "英语（英国）",
	LangPtBR: "葡萄牙语（巴西）",
	LangBg:   "保加利亚语",
	LangCa:   "加泰罗尼亚语",
	LangChr:  "彻罗基语",
	LangHr:   "克罗地亚语",
	LangCs:   "捷克语",
	LangDa:   "丹麦语",
	LangNl:   "荷兰语",
	LangEn:   "英语（美国）",
	LangEt:   "爱沙尼亚语",
	LangFil:  "菲律宾语",
	LangFi:   "芬兰语",
	LangFr:   "法语",
	LangDe:   "德语",
	LangEl:   "希腊语",
	LangGu:   "古吉拉特语",
	LangIw:   "希伯来语",
	LangHi:   "印地语",
	LangHu:   "匈牙利语",
	LangIs:   "冰岛语",
	LangId:   "印度尼西亚语",
	LangIt:   "意大利语",
	LangJa:   "日语",
	LangKn:   "卡纳达语",
	LangKo:   "韩语",
	LangLv:   "拉脱维亚语",
	LangLt:   "立陶宛语",
	LangMs:   "马来语",
	LangMl:   "马拉雅拉姆语",
	LangMr:   "马拉地语",
	LangNo:   "挪威语",
	LangPl:   "波兰语",
	LangPtPT: "葡萄牙语（葡萄牙）",
	LangRo:   "罗马尼亚语",
	LangRu:   "俄语",
	LangSr:   "塞尔维亚语",
	LangZhCN: "中文（中国）",
	LangSk:   "斯洛伐克语",
	LangSl:   "斯洛文尼亚语",
	LangEs:   "西班牙语",
	LangSw:   "斯瓦希里语",
	LangSv:   "瑞典语",
	LangTa:   "泰米尔语",
	LangTe:   "泰卢固语",
	LangTh:   "泰语",
	LangZhTW: "中文（台湾）",
	LangTr:   "土耳其语",
	LangUr:   "乌尔都语",
	LangUk:   "乌克兰语",
	LangVi:   "越南语",
	LangCy:   "威尔士语",
}

// Name 返回语言的中文名称
func (l Lang) Name() string {
	if name, ok := LanguageNames[l]; ok {
		return name
	}
	return string(l)
}
