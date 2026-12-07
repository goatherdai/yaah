package activity

import (
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/goatherdai/yaah/internal/tui/colors"
	"github.com/goatherdai/yaah/internal/tui/lolcat"
)

func newTestRow() *Row {
	th := colors.NewDarkTheme()
	return NewRow(&th)
}

func TestRow_InitialStateIsIdle(t *testing.T) {
	r := newTestRow()
	if r.State() != Idle {
		t.Errorf("initial state = %v; want Idle", r.State())
	}
	if r.Busy() {
		t.Error("initial row should not be busy")
	}
}

func TestRow_SetStateThinking(t *testing.T) {
	r := newTestRow()
	r.SetState(Thinking, "")
	if r.State() != Thinking || !r.Busy() {
		t.Errorf("state = %v, busy = %v; want Thinking, true", r.State(), r.Busy())
	}
}

func TestRow_SetStateIdleClearsStack(t *testing.T) {
	r := newTestRow()
	r.SetState(Thinking, "")
	r.SetState(Tool, "bash")
	r.SetState(Idle, "")
	if r.State() != Idle {
		t.Errorf("state = %v; want Idle", r.State())
	}
	// Restore after Idle should be a no-op.
	r.Restore()
	if r.State() != Idle {
		t.Errorf("state after Restore = %v; want Idle (stack cleared)", r.State())
	}
}

func TestRow_OverlayRestoresBase(t *testing.T) {
	r := newTestRow()
	r.SetState(Thinking, "")
	r.SetState(Tool, "bash")
	if r.State() != Tool {
		t.Fatalf("state = %v; want Tool", r.State())
	}
	r.Restore()
	if r.State() != Thinking {
		t.Errorf("state after Restore = %v; want Thinking", r.State())
	}
}

func TestRow_OverlayReplacesOverlay(t *testing.T) {
	r := newTestRow()
	r.SetState(Thinking, "")
	r.SetState(Tool, "bash")
	r.SetState(SubAgent, "analyst")
	// prev should still be Thinking (base), not Tool
	r.Restore()
	if r.State() != Thinking {
		t.Errorf("state after Restore = %v; want Thinking (base preserved)", r.State())
	}
}

func TestRow_BaseReplacesBase(t *testing.T) {
	r := newTestRow()
	r.SetState(Thinking, "")
	r.SetState(Responding, "")
	if r.State() != Responding {
		t.Errorf("state = %v; want Responding", r.State())
	}
	// prev should be Thinking
	r.SetState(Tool, "read")
	r.Restore()
	if r.State() != Responding {
		t.Errorf("state after Restore = %v; want Responding", r.State())
	}
}

func TestRow_RestoreOnNonOverlayIsNoop(t *testing.T) {
	r := newTestRow()
	r.SetState(Thinking, "")
	r.Restore()
	if r.State() != Thinking {
		t.Errorf("state = %v; want Thinking (no-op restore)", r.State())
	}
}

func TestRow_PreviewClipping(t *testing.T) {
	r := newTestRow()
	r.SetState(Reasoning, "")
	long := strings.Repeat("a", 200)
	r.SetPreview(long)
	if len(r.preview) > previewLen {
		t.Errorf("preview len = %d; want <= %d", len(r.preview), previewLen)
	}
	// Should be the last previewLen runes
	if !strings.HasSuffix(long, r.preview) {
		t.Error("preview should be the trailing portion of the text")
	}
}

func TestRow_PreviewNewlinesReplaced(t *testing.T) {
	r := newTestRow()
	r.SetState(Reasoning, "")
	r.SetPreview("line1\nline2\nline3")
	if strings.Contains(r.preview, "\n") {
		t.Errorf("preview contains newline: %q", r.preview)
	}
	if !strings.Contains(r.preview, "line1 line2 line3") {
		t.Errorf("preview = %q; want newlines replaced with spaces", r.preview)
	}
}

func TestRow_PreviewNotClearedOnSameBaseState(t *testing.T) {
	r := newTestRow()
	r.SetState(Reasoning, "")
	r.SetPreview("some reasoning")
	r.SetState(Reasoning, "updated")
	// Preview should survive because we only clear on non-Reasoning base states
	if r.preview == "" {
		t.Error("preview cleared on same-state transition")
	}
}

func TestRow_PreviewClearedOnDifferentBaseState(t *testing.T) {
	r := newTestRow()
	r.SetState(Reasoning, "")
	r.SetPreview("some reasoning")
	r.SetState(Responding, "")
	if r.preview != "" {
		t.Errorf("preview = %q; want empty after state change", r.preview)
	}
}

func TestRow_SubAgentDetail(t *testing.T) {
	if got := FormatSubAgentDetail("analyst", 1); got != "analyst" {
		t.Errorf("single agent = %q; want %q", got, "analyst")
	}
	if got := FormatSubAgentDetail("analyst", 3); got != "analyst ×3" {
		t.Errorf("multi agent = %q; want %q", got, "analyst ×3")
	}
}

func TestRow_PulseReturnsFalseWhenIdle(t *testing.T) {
	r := newTestRow()
	if r.Pulse() {
		t.Error("Pulse() should return false when Idle")
	}
}

func TestRow_PulseReturnsTrueWhenBusy(t *testing.T) {
	r := newTestRow()
	r.SetState(Thinking, "")
	if !r.Pulse() {
		t.Error("Pulse() should return true when busy")
	}
}

func TestRow_LabelTextThinking(t *testing.T) {
	r := newTestRow()
	r.SetState(Thinking, "")
	r.renderLabel()
	plain := lolcat.StripTags(r.lastLabel)
	if !strings.Contains(plain, "Thinking") {
		t.Errorf("label = %q; want Thinking", plain)
	}
}

func TestRow_LabelTextTool(t *testing.T) {
	r := newTestRow()
	r.SetState(Tool, "bash")
	r.renderLabel()
	plain := lolcat.StripTags(r.lastLabel)
	if !strings.Contains(plain, "Running bash") {
		t.Errorf("label = %q; want Running bash", plain)
	}
}

func TestRow_LabelTextCompacting(t *testing.T) {
	// yaah-auc6: no gauge, no bogus token detail — just "Compacting…".
	r := newTestRow()
	r.SetState(Compacting, "12.3K→4.0K")
	r.renderLabel()
	plain := lolcat.StripTags(r.lastLabel)
	if !strings.Contains(plain, "Compacting…") {
		t.Errorf("label = %q; want plain Compacting…", plain)
	}
	if strings.Contains(plain, "12.3K") {
		t.Errorf("label = %q; compaction detail must not render", plain)
	}
	if got := r.GetItemCount(); got != 2 {
		t.Errorf("activity row has %d children, want 2 (spinner + label); a gauge would add a third", got)
	}
}

func TestRow_LabelTextIdleBlank(t *testing.T) {
	r := newTestRow()
	r.SetState(Idle, "")
	r.renderLabel()
	if r.lastLabel != "" {
		t.Errorf("label = %q; want empty when Idle", r.lastLabel)
	}
}

func TestRow_LabelTextIdleEphemeral(t *testing.T) {
	r := newTestRow()
	r.SetState(Idle, "")
	r.SetEphemeral("Found at line 42")
	r.renderLabel()
	if !strings.Contains(r.lastLabel, "Found at line 42") {
		t.Errorf("label = %q; want ephemeral message", r.lastLabel)
	}
}

func TestRow_EphemeralClearedOnBusy(t *testing.T) {
	r := newTestRow()
	r.SetState(Idle, "")
	r.SetEphemeral("toast")
	r.SetState(Thinking, "")
	// Ephemeral is cleared when entering a non-Idle state
	r.renderLabel()
	if strings.Contains(r.lastLabel, "toast") {
		t.Error("ephemeral should be cleared when leaving Idle")
	}
}

func TestRow_ElapsedShown(t *testing.T) {
	r := newTestRow()
	r.SetState(Thinking, "")
	r.enteredAt = time.Now().Add(-5 * time.Second)
	r.renderLabel()
	if !strings.Contains(r.lastLabel, "5s") {
		t.Errorf("label = %q; want elapsed 5s", r.lastLabel)
	}
}

func TestRow_StateLabels(t *testing.T) {
	tests := []struct {
		state  State
		detail string
		want   string
	}{
		{Thinking, "", "Thinking…"},
		{Reasoning, "", "Reasoning"},
		{Responding, "", "Responding"},
		{Tool, "bash", "Running bash…"},
		{Tool, "", "Running tool…"},
		{SubAgent, "analyst", "Sub-agent analyst"},
		{SubAgent, "", "Sub-agent"},
		{Compacting, "12K→4K", "Compacting…"},
		{Compacting, "", "Compacting…"},
		{Approving, "", "Awaiting approval…"},
		{Asking, "", "Awaiting input…"},
	}
	for _, tt := range tests {
		r := newTestRow()
		r.state = tt.state
		r.detail = tt.detail
		got := r.stateLabel()
		if got != tt.want {
			t.Errorf("stateLabel(%v, %q) = %q; want %q", tt.state, tt.detail, got, tt.want)
		}
	}
}

// A base update beneath an overlay must not disturb the overlay: the
// old rule stored the overlay as its own restore target, so a reasoning
// tick during a tool made the tool's end pop back to a stale Tool.
func TestRow_SetBaseUnderOverlayKeepsTheOverlay(t *testing.T) {
	r := newTestRow()
	r.SetState(Responding, "")
	r.SetState(Tool, "bash")
	r.SetBase(Reasoning, "")
	if r.State() != Tool || r.Detail() != "bash" {
		t.Fatalf("state after SetBase under an overlay = %v %q; want Tool \"bash\"", r.State(), r.Detail())
	}
	r.SetPreview("thinking")
	if r.State() != Tool {
		t.Fatalf("a preview changed the state to %v; want Tool", r.State())
	}
	r.Restore()
	if r.State() != Reasoning {
		t.Fatalf("restored state = %v; want Reasoning, the updated base", r.State())
	}
}

func TestRow_SetBaseWithoutOverlayIsSetState(t *testing.T) {
	r := newTestRow()
	r.SetBase(Thinking, "")
	if r.State() != Thinking || !r.Busy() {
		t.Fatalf("state = %v, busy = %v; want Thinking, true", r.State(), r.Busy())
	}
}

// SetDetail changes the subject, not the activity: the elapsed clock of
// the overlay must not restart when a second tool starts or one ends.
func TestRow_SetDetailKeepsEnteredAt(t *testing.T) {
	r := newTestRow()
	r.SetState(Tool, "bash")
	entered := r.enteredAt
	time.Sleep(2 * time.Millisecond)
	r.SetDetail("read")
	if !r.enteredAt.Equal(entered) {
		t.Error("SetDetail restarted the elapsed clock")
	}
	if r.Detail() != "read" {
		t.Errorf("detail = %q; want \"read\"", r.Detail())
	}
}

// TestRow_SurroundBackground pins the activity line to the theme's surround:
// it is chrome around the conversation, so it must not assume the terminal's
// background is black. An empty SurroundBg is the sentinel for the terminal's
// own background, which must survive as an opt-out.
func TestRow_SurroundBackground(t *testing.T) {
	th := colors.NewDarkTheme()
	r := NewRow(&th)
	if got, want := r.GetBackgroundColor(), th.SurroundColor(); got != want {
		t.Errorf("flex background = %v, want the surround %v", got, want)
	}
	if got, want := r.label.GetBackgroundColor(), th.SurroundColor(); got != want {
		t.Errorf("label background = %v, want the surround %v", got, want)
	}

	sentinel := colors.NewDarkTheme()
	sentinel.SurroundBg = ""
	sr := NewRow(&sentinel)
	if got := sr.GetBackgroundColor(); got != tcell.ColorDefault {
		t.Errorf("flex background = %v, want the terminal default", got)
	}
	if got := sr.label.GetBackgroundColor(); got != tcell.ColorDefault {
		t.Errorf("label background = %v, want the terminal default", got)
	}
}

// TestRow_LabelCarriesNoZoomIndicator pins the retirement (yaah-p4p5): the
// transcript zoom level is a key/value row in the info pane's yaah section and
// is named NOWHERE else, so this line must paint no level tag in any state —
// busy, idle, or carrying an ephemeral toast (the three shapes the retired tag
// used to decorate). The assertion is on the RENDERED label rather than on the
// absence of a field: a re-added tag would land in lastLabel, and a field-only
// check would stay green while the screen grew chrome again.
func TestRow_LabelCarriesNoZoomIndicator(t *testing.T) {
	r := newTestRow()
	for _, tc := range []struct {
		state  State
		detail string
	}{
		{Idle, ""},
		{Thinking, ""},
		{Reasoning, ""},
		{Responding, ""},
		{Tool, "bash"},
		{SubAgent, "explorer ×2"},
		{Compacting, "12.3K→4.0K"},
		{Approving, ""},
		{Asking, ""},
	} {
		r.SetState(tc.state, tc.detail)
		r.renderLabel()
		if got := lolcat.StripTags(r.lastLabel); strings.Contains(strings.ToLower(got), "zoom") {
			t.Errorf("state %v painted %q on the activity label; the zoom level belongs in the info pane", tc.state, got)
		}
	}

	r.SetState(Idle, "")
	r.SetEphemeral("Found at line 42")
	r.renderLabel()
	if got := lolcat.StripTags(r.lastLabel); strings.Contains(strings.ToLower(got), "zoom") {
		t.Errorf("the ephemeral label carries %q; a status toast is not the ladder's indicator", got)
	}
}
