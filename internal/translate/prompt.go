package translate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// Ports of call_api.py prompt helpers. Keep them byte-identical to the Python
// version so the public API is prompted exactly like the reference script.

const defaultGenre = "文本"

var constraintTags = []string{"【硬性要求】", "【注意】", "【软性要求】"}

// ParseGlossaryTerms accepts a JSON file path, an inline JSON object, or delimited
// pairs ("k:v, k2->v2", full-width separators allowed) and returns "A→B" terms.
func ParseGlossaryTerms(input string) []string {
	input = strings.TrimSpace(input)
	if input == "" {
		return nil
	}

	// Case 1: path of an existing JSON file.
	if st, err := os.Stat(input); err == nil && !st.IsDir() {
		if data, err := os.ReadFile(input); err == nil {
			if terms, ok := orderedJSONTerms(data); ok {
				return terms
			}
		}
	}

	// Case 2: inline JSON object.
	if strings.HasPrefix(input, "{") && strings.HasSuffix(input, "}") {
		if terms, ok := orderedJSONTerms([]byte(input)); ok {
			return terms
		}
	}

	// Case 3: delimited pairs separated by "," or "，".
	var pairs []string
	for _, item := range strings.Split(strings.ReplaceAll(input, "，", ","), ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		matched := false
		for _, sep := range []string{"->", "→", ":", "："} {
			if k, v, ok := strings.Cut(item, sep); ok {
				pairs = append(pairs, strings.TrimSpace(k)+"→"+strings.TrimSpace(v))
				matched = true
				break
			}
		}
		if !matched {
			pairs = append(pairs, item)
		}
	}
	return pairs
}

// orderedJSONTerms decodes a JSON object preserving key order (Python dicts are
// ordered, Go maps are not).
func orderedJSONTerms(data []byte) ([]string, bool) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, false
	}
	var terms []string
	seen := map[string]int{} // duplicate keys: first position, last value (dict semantics)
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, false
		}
		key, _ := keyTok.(string)
		var val any
		if err := dec.Decode(&val); err != nil {
			return nil, false
		}
		term := strings.TrimSpace(key) + "→" + strings.TrimSpace(pyStr(val))
		if i, ok := seen[key]; ok {
			terms[i] = term
		} else {
			seen[key] = len(terms)
			terms = append(terms, term)
		}
	}
	if _, err := dec.Token(); err != nil {
		return nil, false
	}
	// json.loads rejects trailing data, e.g. `{"a":"b"} {"c":"d"}`.
	if _, err := dec.Token(); err != io.EOF {
		return nil, false
	}
	return terms, true
}

// pyStr approximates Python's str() for JSON-decoded scalars.
func pyStr(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case nil:
		return "None"
	case bool:
		if t {
			return "True"
		}
		return "False"
	case json.Number:
		return t.String()
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}

func sourceName(source string) string {
	if source == "" || strings.EqualFold(source, "auto") {
		return ""
	}
	if n, ok := LangName(source); ok {
		return n
	}
	return source
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.Split(s, "\n")
}

// BuildPrompt ports call_api.py::build_prompt (text translation).
func BuildPrompt(text, target, source, instruction, glossary string) (string, error) {
	tgtName, ok := LangName(target)
	if !ok {
		return "", fmt.Errorf("unknown target language code: %s", target)
	}
	srcName := sourceName(source)

	var constraints []string
	if glossary != "" {
		if terms := ParseGlossaryTerms(glossary); len(terms) > 0 {
			constraints = append(constraints, "【硬性要求】专名/术语对照: "+strings.Join(terms, "、"))
		}
	}
	if instruction != "" {
		for _, line := range splitLines(strings.TrimSpace(instruction)) {
			line = strings.TrimLeft(strings.TrimSpace(line), "0123456789. ")
			if line == "" {
				continue
			}
			tagged := false
			for _, tag := range constraintTags {
				if strings.HasPrefix(line, tag) {
					tagged = true
					break
				}
			}
			if tagged {
				constraints = append(constraints, line)
			} else {
				constraints = append(constraints, "【注意】"+line)
			}
		}
	}

	stripped := strings.TrimSpace(text)
	if len(constraints) > 0 {
		headerSrc := defaultGenre
		if srcName != "" {
			headerSrc = srcName + defaultGenre
		}
		header := fmt.Sprintf("请将以下%s翻译成%s，并且严格遵循所有约束要求。", headerSrc, tgtName)
		reqLines := make([]string, len(constraints))
		for i, c := range constraints {
			reqLines[i] = fmt.Sprintf("%d. %s", i+1, c)
		}

		isJSON := false
		if strings.HasPrefix(stripped, "{") && strings.HasSuffix(stripped, "}") {
			var obj map[string]any
			isJSON = json.Unmarshal([]byte(stripped), &obj) == nil
		}
		mentionsJSON := false
		for _, c := range constraints {
			if strings.Contains(c, "JSON") || strings.Contains(c, "json") {
				mentionsJSON = true
				break
			}
		}
		suffix := "只输出译文，不要有任何额外说明。"
		if isJSON && mentionsJSON {
			suffix = "请以相同的 JSON 格式输出翻译结果，key 保持不变，value 为对应译文。只输出 JSON，不要有任何额外说明。"
		}

		return header + "\n\n" +
			"【源文】\n" +
			stripped + "\n\n" +
			"【约束要求】\n" +
			strings.Join(reqLines, "\n") + "\n\n" +
			suffix, nil
	}

	if srcName != "" {
		return fmt.Sprintf("请将以下%s文本翻译为%s，直接输出翻译结果，不要进行任何解释。\n\n%s", srcName, tgtName, stripped), nil
	}
	return fmt.Sprintf("请将以下文本翻译为%s，直接输出翻译结果，不要进行任何解释。\n\n%s", tgtName, stripped), nil
}

// BuildImagePrompt ports the --image branch of call_api.py::main. text is optional
// reference text shown alongside the image.
func BuildImagePrompt(text, target, source, instruction, glossary string) (string, error) {
	tgtName, ok := LangName(target)
	if !ok {
		return "", fmt.Errorf("unknown target language code: %s", target)
	}
	srcName := sourceName(source)

	base := fmt.Sprintf("请将图片中的文本翻译为%s，直接输出翻译结果，不要进行任何解释。", tgtName)
	if srcName != "" {
		base = fmt.Sprintf("请将图片中的%s文本翻译为%s，直接输出翻译结果，不要进行任何解释。", srcName, tgtName)
	}

	text = strings.TrimSpace(text)
	if text == "" && instruction == "" && glossary == "" {
		return base, nil
	}
	var extras []string
	if text != "" {
		extras = append(extras, "【参考文本/关注内容】\n"+text)
	}
	if instruction != "" {
		extras = append(extras, "【指令要求】"+instruction)
	}
	if glossary != "" {
		if terms := ParseGlossaryTerms(glossary); len(terms) > 0 {
			extras = append(extras, "【术语对照】"+strings.Join(terms, "、"))
		}
	}
	return base + "\n\n" + strings.Join(extras, "\n\n") + "\n\n只输出翻译结果，不要进行任何解释。", nil
}

// StripThink removes a leading chain-of-thought block if the model emitted one.
func StripThink(text string) string {
	if _, after, ok := strings.Cut(text, "</think>"); ok {
		text = after
	}
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(text), "<think>"))
}
