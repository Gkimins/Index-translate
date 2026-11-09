package translate

import (
	"strings"
	"unicode"
)

// Lang is a target/source language supported by Index-Translate.
type Lang struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// Langs mirrors call_api.py::LANG_NAMES (order kept for the UI dropdown).
var Langs = []Lang{
	{"en", "英语"}, {"zh", "中文"}, {"de", "德语"}, {"fr", "法语"}, {"es", "西班牙语"},
	{"ja", "日语"}, {"ko", "韩语"}, {"pt", "葡萄牙语"}, {"ru", "俄语"}, {"ar", "阿拉伯语"},
	{"it", "意大利语"}, {"nl", "荷兰语"}, {"pl", "波兰语"}, {"ro", "罗马尼亚语"},
	{"sv", "瑞典语"}, {"tr", "土耳其语"}, {"hi", "印地语"}, {"vi", "越南语"},
	{"th", "泰语"}, {"id", "印尼语"}, {"ms", "马来语"}, {"fil", "菲律宾语"},
	{"ukr_cyrl", "乌克兰语"}, {"fas_arab", "波斯语"}, {"ces_latn", "捷克语"},
	{"ell_grek", "希腊语"}, {"dan_latn", "丹麦语"}, {"hun_latn", "匈牙利语"},
	{"fin_latn", "芬兰语"}, {"nob_latn", "书面挪威语"}, {"slk_latn", "斯洛伐克语"},
	{"bul_cyrl", "保加利亚语"},
}

var langNames = func() map[string]string {
	m := make(map[string]string, len(Langs))
	for _, l := range Langs {
		m[l.Code] = l.Name
	}
	return m
}()

// LangName returns the Chinese display name used inside prompts.
func LangName(code string) (string, bool) {
	n, ok := langNames[strings.ToLower(code)]
	return n, ok
}

// DetectTarget implements the auto mode rule: if the first letter of the input is
// Latin (English) translate to Chinese, otherwise translate to English. Input with
// no letters at all (empty, digits, image only) defaults to Chinese.
func DetectTarget(text string) string {
	for _, r := range text {
		if !unicode.IsLetter(r) {
			continue
		}
		if unicode.Is(unicode.Latin, r) {
			return "zh"
		}
		return "en"
	}
	return "zh"
}
