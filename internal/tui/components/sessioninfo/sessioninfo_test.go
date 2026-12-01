package sessioninfo

import (
	"strings"
	"testing"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/rivo/tview"
)

func TestFormat(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Format(Info{Provider: "openai", Model: "gpt-4", Status: "idle"}, &th)
	if !strings.Contains(out, "openai") {
		t.Errorf("should contain provider, got %q", out)
	}
	if !strings.Contains(out, "gpt-4") {
		t.Errorf("should contain model, got %q", out)
	}
	if strings.Contains(out, "Version:") {
		t.Errorf("should not contain a Version row (lives in the yaah section), got %q", out)
	}
}

func TestFormat_EmptyFields(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Format(Info{}, &th)
	if out == "" {
		t.Error("should still produce output with empty fields")
	}
}

func TestHeader_Release(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Header(Yaah{Version: "v1.2.3-9-gc9023a91", EmbeddingEnabled: true}, &th)
	if !strings.Contains(out, "yaah\n") {
		t.Errorf("header = %q, want yaah heading", out)
	}
	if !strings.Contains(out, "Version: "+th.Tag(th.Detail, "1.2.3")) {
		t.Errorf("header = %q, want Version: 1.2.3", out)
	}
	if strings.Contains(out, "dev") {
		t.Errorf("release header should not say dev, got %q", out)
	}
}

func TestHeader_NoPrefix(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Header(Yaah{Version: "1.2.3"}, &th)
	if !strings.Contains(out, "Version: "+th.Tag(th.Detail, "1.2.3")) {
		t.Errorf("header = %q, want Version: 1.2.3", out)
	}
}

func TestHeader_Dev(t *testing.T) {
	th := colors.NewDarkTheme()
	for _, v := range []string{"", "0.0.0", "dev", "(devel)"} {
		out := Header(Yaah{Version: v}, &th)
		if !strings.Contains(out, "Version: "+th.Tag(th.Detail, "dev")) {
			t.Errorf("Header(%q) = %q, want Version: dev", v, out)
		}
	}
}

func TestHeader_Embedding(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Header(Yaah{Version: "1.2.3", EmbeddingEnabled: true}, &th)
	if !strings.Contains(out, "Embedding: "+th.Tag(th.Detail, "active")) {
		t.Errorf("header = %q, want Embedding: active", out)
	}
	out = Header(Yaah{Version: "1.2.3"}, &th)
	if !strings.Contains(out, "Embedding: "+th.Tag(th.Dim, "inactive")) {
		t.Errorf("header = %q, want Embedding: inactive", out)
	}
}

func TestHeader_Cwd(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Header(Yaah{Version: "1.2.3", Cwd: "/home/greg/Code"}, &th)
	if !strings.Contains(out, "Cwd: "+th.Tag(th.Detail, "/home/greg/Code")) {
		t.Errorf("header = %q, want Cwd: /home/greg/Code", out)
	}
	out = Header(Yaah{Version: "1.2.3"}, &th)
	if strings.Contains(out, "Cwd:") {
		t.Errorf("empty cwd should omit the row, got %q", out)
	}
}

func TestHeader_CwdEscaped(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Header(Yaah{Version: "1.2.3", Cwd: "/tmp/weird [path]"}, &th)
	if !strings.Contains(out, "Cwd: "+th.Tag(th.Detail, tview.Escape("/tmp/weird [path]"))) {
		t.Errorf("header = %q, want escaped Cwd row", out)
	}
}

func TestHeader_CwdHexTagEscaped(t *testing.T) {
	// tview.Escape's class includes # and ", so a hex-color tag shaped by
	// a directory name is neutralized rather than interpreted as dynamic
	// colour formatting. Pinned here rather than trusted (same posture as
	// the toolblock arg pin).
	th := colors.NewDarkTheme()
	out := Header(Yaah{Version: "1.2.3", Cwd: "/tmp/[#ff0000]"}, &th)
	want := "Cwd: " + th.Tag(th.Detail, tview.Escape("/tmp/[#ff0000]"))
	if !strings.Contains(out, want) {
		t.Errorf("header = %q, want %q", out, want)
	}
}

func TestHeader_CwdControlRunesStripped(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Header(Yaah{Version: "1.2.3", Cwd: "/tmp/new\nline\x1b[31m"}, &th)
	if strings.ContainsRune(out, '\x1b') {
		t.Errorf("header = %q, ESC should be stripped from the cwd row", out)
	}
	// Four lines exactly: yaah, Version, Embedding, Cwd — the stripped
	// newline must not add a fifth.
	if got := strings.Count(out, "\n"); got != 4 {
		t.Errorf("header = %q, want 4 newline-terminated rows, got %d", out, got)
	}
	want := "Cwd: " + th.Tag(th.Detail, tview.Escape("/tmp/newline[31m"))
	if !strings.Contains(out, want) {
		t.Errorf("header = %q, want %q", out, want)
	}
}

func TestHeader_RowOrder(t *testing.T) {
	th := colors.NewDarkTheme()
	out := Header(Yaah{Version: "1.2.3", EmbeddingEnabled: true, Cwd: "/tmp"}, &th)
	prev := strings.Index(out, "yaah\n")
	for _, row := range []string{"Version:", "Embedding:", "Cwd:"} {
		idx := strings.Index(out, row)
		if idx < 0 {
			t.Errorf("header = %q, want a %s row", out, row)
			continue
		}
		if idx < prev {
			t.Errorf("header = %q, %s should come after the previous row", out, row)
		}
		prev = idx
	}
}

func TestShortVersion_Plain(t *testing.T) {
	if got := shortVersion("1.2.3"); got != "1.2.3" {
		t.Errorf("shortVersion(1.2.3) = %q, want 1.2.3", got)
	}
}

func TestShortVersion_WithCommit(t *testing.T) {
	if got := shortVersion("1.2.3-abc1234"); got != "1.2.3" {
		t.Errorf("shortVersion should strip commit suffix, got %q", got)
	}
}

func TestShortVersion_Empty(t *testing.T) {
	if got := shortVersion(""); got != "" {
		t.Errorf("shortVersion(\"\") = %q, want empty", got)
	}
}

func TestShortVersion_MultipleDashes(t *testing.T) {
	if got := shortVersion("1.2.3-beta-1-abc"); got != "1.2.3" {
		t.Errorf("shortVersion should strip at first dash, got %q", got)
	}
}
