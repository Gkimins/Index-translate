"""Regenerate internal/translate/testdata/prompts.json from call_api.py (parity golden)."""
import json
import os
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, ROOT)
import call_api as c  # noqa: E402

TEXT_CASES = [
    ("Hello, world!", "zh", "auto", "", ""),
    ("技术赋能创作", "en", "zh", "", ""),
    ("碳纤维的好处就是它抗裂缝。", "en", "auto", "", "碳纤维:carbon fiber， 抗裂缝->crack resistance, 单词"),
    ('{"title": "用户协议", "version": "1.0.0"}', "en", "auto", "严格保留合法 JSON 语法格式，仅翻译 value 文本", ""),
    ("  some text  ", "ja", "en", "1. keep tone\n2. 【硬性要求】no emoji\n\n", '{"b": "B", "a": 1, "c": true}'),
    ("x", "zh", "xx_custom", "note", "k：v"),
]


def image_prompt(text, target, source, instruction, glossary):
    # Same logic as the --image branch of call_api.main.
    tgt_name = c.LANG_NAMES[target]
    has_source = bool(source) and source.lower() not in ("auto", "")
    src_name = c.LANG_NAMES.get(source.lower(), source) if has_source else ""
    base = (f"请将图片中的{src_name}文本翻译为{tgt_name}，直接输出翻译结果，不要进行任何解释。" if src_name
            else f"请将图片中的文本翻译为{tgt_name}，直接输出翻译结果，不要进行任何解释。")
    text = text.strip()
    if text or instruction or glossary:
        extras = []
        if text:
            extras.append(f"【参考文本/关注内容】\n{text}")
        if instruction:
            extras.append(f"【指令要求】{instruction}")
        if glossary:
            terms = c.parse_glossary_terms(glossary)
            if terms:
                extras.append(f"【术语对照】{'、'.join(terms)}")
        return f"{base}\n\n" + "\n\n".join(extras) + "\n\n只输出翻译结果，不要进行任何解释。"
    return base


IMAGE_CASES = [
    ("", "zh", "auto", "", ""),
    ("title only", "en", "ja", "keep layout", "a:b"),
]

out = {
    "text": [dict(text=t, target=tg, source=s, instruction=i, glossary=g, want=c.build_prompt(t, tg, s, i, g))
             for t, tg, s, i, g in TEXT_CASES],
    "image": [dict(text=t, target=tg, source=s, instruction=i, glossary=g, want=image_prompt(t, tg, s, i, g))
              for t, tg, s, i, g in IMAGE_CASES],
}
path = os.path.join(ROOT, "internal", "translate", "testdata", "prompts.json")
with open(path, "w", encoding="utf-8") as f:
    json.dump(out, f, ensure_ascii=False, indent=1)
print("wrote", path)
