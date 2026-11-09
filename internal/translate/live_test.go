package translate

import (
	"context"
	"encoding/base64"
	"os"
	"strings"
	"testing"
	"time"
)

// Live tests hit the public API; run with INDEX_TRANSLATE_LIVE=1.
func liveClient(t *testing.T) *Client {
	t.Helper()
	if os.Getenv("INDEX_TRANSLATE_LIVE") == "" {
		t.Skip("set INDEX_TRANSLATE_LIVE=1 to call the public API")
	}
	return NewClient("", "")
}

func TestLiveText(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	for _, in := range []string{"Hello, world! Technology empowers creativity.", "技术赋能创作，让交流跨越语言的界限。"} {
		var n int
		out, err := c.Stream(ctx, Request{Text: in, Target: "auto"}, func(string) { n++ })
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%q -> %q (%d chunks)", in, out, n)
		if strings.TrimSpace(out) == "" {
			t.Fatal("empty translation")
		}
	}
}

func TestLiveImage(t *testing.T) {
	c := liveClient(t)
	path := os.Getenv("INDEX_TRANSLATE_IMAGE")
	if path == "" {
		t.Skip("set INDEX_TRANSLATE_IMAGE=<png> to test image translation")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	img := "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
	out, err := c.Stream(ctx, Request{Image: img, Target: "zh"}, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("image -> %q", out)
	if strings.TrimSpace(out) == "" {
		t.Fatal("empty translation")
	}
}
