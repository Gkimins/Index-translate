package translate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

type goldenCase struct {
	Text, Target, Source, Instruction, Glossary, Want string
}

// testdata/prompts.json is generated from call_api.py by scripts/gen_golden.py.
func loadGolden(t *testing.T) map[string][]goldenCase {
	t.Helper()
	data, err := os.ReadFile("testdata/prompts.json")
	if err != nil {
		t.Fatal(err)
	}
	var g map[string][]goldenCase
	if err := json.Unmarshal(data, &g); err != nil {
		t.Fatal(err)
	}
	return g
}

func TestBuildPromptParity(t *testing.T) {
	for i, c := range loadGolden(t)["text"] {
		got, err := BuildPrompt(c.Text, c.Target, c.Source, c.Instruction, c.Glossary)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if got != c.Want {
			t.Errorf("case %d mismatch\n got: %q\nwant: %q", i, got, c.Want)
		}
	}
}

func TestBuildImagePromptParity(t *testing.T) {
	for i, c := range loadGolden(t)["image"] {
		got, err := BuildImagePrompt(c.Text, c.Target, c.Source, c.Instruction, c.Glossary)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if got != c.Want {
			t.Errorf("case %d mismatch\n got: %q\nwant: %q", i, got, c.Want)
		}
	}
}

func TestBuildPromptUnknownTarget(t *testing.T) {
	if _, err := BuildPrompt("hi", "xx", "auto", "", ""); err == nil {
		t.Fatal("expected error for unknown target")
	}
}

// Python dict/json.loads semantics: duplicate keys keep first position and last
// value; trailing data is not JSON and falls through to delimited pairs.
func TestParseGlossaryJSONEdgeCases(t *testing.T) {
	cases := map[string]string{
		`{"a":"1","b":"2","a":"3"}`: "a→3|b→2",
		`{"a":"b"} {"c":"d"}`:       `{"a"→"b"} {"c":"d"}`,
	}
	for in, want := range cases {
		if got := strings.Join(ParseGlossaryTerms(in), "|"); got != want {
			t.Errorf("ParseGlossaryTerms(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDetectTarget(t *testing.T) {
	cases := map[string]string{
		"Hello world":  "zh",
		"  123, hello": "zh",
		"你好 world":     "en",
		"こんにちは":        "en",
		"Привет":       "en", // Cyrillic is not English
		"Café au lait": "zh",
		"":             "zh",
		"2024 年":       "en",
		"\n\t  ok":     "zh",
	}
	for in, want := range cases {
		if got := DetectTarget(in); got != want {
			t.Errorf("DetectTarget(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestStripThink(t *testing.T) {
	cases := map[string]string{
		"<think>x</think>\n 你好 ": "你好",
		"  <think>你好":            "你好",
		"plain":                  "plain",
	}
	for in, want := range cases {
		if got := StripThink(in); got != want {
			t.Errorf("StripThink(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStreamSSE(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, s := range []string{
			`{"choices":[{"delta":{"role":"assistant"}}]}`,
			`{"choices":[]}`,
			`{"choices":[{"delta":{"content":"你"}}]}`,
			`not json`,
			`{"choices":[{"delta":{"content":"好"}}]}`,
		} {
			fmt.Fprintf(w, "data: %s\n\n", s)
		}
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	c := NewClient(srv.URL+"/v1/", "")
	var deltas []string
	out, err := c.Stream(context.Background(), Request{Text: "Hello", Target: "auto"}, func(d string) {
		deltas = append(deltas, d)
	})
	if err != nil {
		t.Fatal(err)
	}
	if out != "你好" || strings.Join(deltas, "|") != "你|好" {
		t.Fatalf("out=%q deltas=%v", out, deltas)
	}
	if gotBody["model"] != DefaultModel || gotBody["stream"] != true {
		t.Fatalf("unexpected payload: %v", gotBody)
	}
	kw, _ := gotBody["chat_template_kwargs"].(map[string]any)
	if kw["enable_thinking"] != false {
		t.Fatalf("enable_thinking not false: %v", gotBody)
	}
	msgs := gotBody["messages"].([]any)
	content := msgs[0].(map[string]any)["content"].(string)
	if !strings.HasPrefix(content, "请将以下文本翻译为中文") {
		t.Fatalf("auto target not resolved to zh: %q", content)
	}
}

func TestStreamImagePayload(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"译文"}}]}`)
	}))
	defer srv.Close()

	out, err := NewClient(srv.URL, "m").Stream(context.Background(),
		Request{Image: "data:image/png;base64,AAAA", Target: "en"}, func(string) {})
	if err != nil || out != "译文" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	parts := gotBody["messages"].([]any)[0].(map[string]any)["content"].([]any)
	if len(parts) != 2 || parts[1].(map[string]any)["type"] != "image_url" {
		t.Fatalf("unexpected parts: %v", parts)
	}
}

func TestStreamHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	_, err := NewClient(srv.URL, "").Stream(context.Background(), Request{Text: "hi", Target: "zh"}, func(string) {})
	if err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("want 429 error, got %v", err)
	}
}

func TestEmptyInput(t *testing.T) {
	if _, err := BuildMessageContent(Request{Text: "   ", Target: "zh"}); err == nil {
		t.Fatal("expected empty input error")
	}
}
