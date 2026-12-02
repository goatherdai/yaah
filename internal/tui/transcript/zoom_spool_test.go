package transcript

import (
	"strings"
	"testing"
	"time"

	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/components/toolblock"
)

// TestZoomLevel_FourPaintsTheLoadedSpool pins the render half of the top rung
// (yaah-zstk): when a block holds bounded spool content, level 4 paints THAT
// instead of the published truncated result, and the truncation notice — which
// describes a cut the top rung does not show — is gone. Level 3 keeps the
// published result and its notice.
//
// The content is written straight onto the block here, because this test pins
// the RENDERER's contract; the ingestion seam (an event's spill path turning
// into loaded content) is pinned in internal/tui on painted App cells.
//
// Level 4 is DORMANT since yaah-fhot (retired from the ladder, engine kept): the
// level reaches paintAt through Model.SetLevel, whose bound is the RENDER
// bound (colors.ClampRenderLevel) rather than the ladder's, which is the seam
// that keeps this dormant rendering under test.
func TestZoomLevel_FourPaintsTheLoadedSpool(t *testing.T) {
	th := colors.NewDarkTheme()
	m := NewModel(&th)
	p := NewPane(m)
	p.SetBorder(false)
	p.SetRect(0, 0, 90, 40)
	sim := newSim(t, 90, 40)
	w := p.ContentWidth()

	published := "HEAD-KEPT-BY-THE-CAP\n...[output truncated at 500 lines / 20000 bytes" +
		" — full output at the spill. To read portions, use the read tool]..."
	tb := toolblock.New("t1", "mytool", "mytool --inline-args", &th)
	tb.Seal(toolblock.Done, "mytool \u00b7 done", published, time.Second)
	tb.SetSpillPath("/spill/1-tool.txt")
	m.Append(ToolItem(tb))
	if !m.SetToolSpillContent("t1", toolblock.SpoolContent{
		Lines: []string{"HEAD-KEPT-BY-THE-CAP", "MIDDLE-OF-THE-SPILL", "TAIL-ONLY-WHEN-SPOOLED"},
	}) {
		t.Fatal("the block did not take the loaded spool content")
	}
	m.Repaint(w)

	l3 := strings.Join(paintAt(t, m, p, sim, colors.LevelFull), "\n")
	if strings.Contains(l3, "TAIL-ONLY-WHEN-SPOOLED") || strings.Contains(l3, "MIDDLE-OF-THE-SPILL") {
		t.Fatalf("level 3 painted the spooled content (the top rung is the only gate):\n%s", l3)
	}
	if !strings.Contains(l3, "output truncated") {
		t.Fatalf("level 3 did not paint the published truncated result:\n%s", l3)
	}

	l4 := strings.Join(paintAt(t, m, p, sim, colors.LevelEverything), "\n")
	if !strings.Contains(l4, "TAIL-ONLY-WHEN-SPOOLED") {
		t.Fatalf("level 4 did not paint the loaded spool content:\n%s", l4)
	}
	if strings.Contains(l4, "output truncated") {
		t.Fatalf("level 4 painted the truncation notice over the full content:\n%s", l4)
	}

	// Zooming back out restores the published result: the loaded content is a
	// level gate, not a rewrite of what the block publishes.
	back := strings.Join(paintAt(t, m, p, sim, colors.LevelFull), "\n")
	if strings.Contains(back, "TAIL-ONLY-WHEN-SPOOLED") || !strings.Contains(back, "output truncated") {
		t.Fatalf("zooming out did not restore the published result:\n%s", back)
	}
}

// TestZoomLevel_FourWithoutSpoolMatchesFull is the degenerate half: no spill,
// nothing more to show, so the top rung paints exactly what the full rung
// paints. A difference here would be invented content.
func TestZoomLevel_FourWithoutSpoolMatchesFull(t *testing.T) {
	m, p := zoomFixture(t)
	sim := newSim(t, 90, 40)

	l3 := strings.Join(paintAt(t, m, p, sim, colors.LevelFull), "\n")
	l4 := strings.Join(paintAt(t, m, p, sim, colors.LevelEverything), "\n")
	if l3 != l4 {
		t.Fatalf("level 4 painted differently from level 3 with no spill present:\nL3:\n%s\nL4:\n%s", l3, l4)
	}
}
