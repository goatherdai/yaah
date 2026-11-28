package yaah

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// workUnitTree mirrors the real tree's persistent flags so the conflict guard
// is exercised through cobra's parser, including NoOptDefVal on a bare -w.
func workUnitTree() *cobra.Command {
	root := &cobra.Command{Use: "yaah"}
	root.PersistentFlags().StringP("work-unit", "w", "", "")
	root.PersistentFlags().Lookup("work-unit").NoOptDefVal = workUnitAutoName
	root.PersistentFlags().String("resume", "", "")
	root.PersistentFlags().String("session", "", "")
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		if err := rejectWorkUnitWithResume(cmd); err != nil {
			return err
		}
		normalizeWorkUnitFlag(cmd)
		return nil
	}
	root.Run = func(*cobra.Command, []string) {}
	return root
}

func TestRejectWorkUnitWithResume(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"bare flag starts a new session", []string{"-w"}, ""},
		{"named work unit starts a new session", []string{"--work-unit=wu-test"}, ""},
		{"resume without work unit", []string{"--resume", "sess-123"}, ""},
		{"work unit with resume", []string{"-w", "--resume", "sess-123"}, "--work-unit and --resume are mutually exclusive"},
		{"work unit with session", []string{"-w=wu-test", "--session", "sess-123"}, "--work-unit and --session are mutually exclusive"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := workUnitTree()
			root.SetArgs(tt.args)
			root.SetOut(&bytes.Buffer{})
			root.SetErr(&bytes.Buffer{})
			err := root.Execute()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Execute(%v): %v", tt.args, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Execute(%v) = %v, want error containing %q", tt.args, err, tt.wantErr)
			}
		})
	}
}

func TestExplicitEmptyWorkUnitBecomesAuto(t *testing.T) {
	orig := workUnitName
	t.Cleanup(func() { workUnitName = orig })
	workUnitName = ""
	root := workUnitTree()
	root.SetArgs([]string{"--work-unit="})
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	if err := root.Execute(); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if workUnitName != workUnitAutoName {
		t.Errorf("workUnitName = %q, want %q", workUnitName, workUnitAutoName)
	}
}

func TestWorkUnitFlagDoesNotLeakAcrossExecute(t *testing.T) {
	orig := workUnitName
	t.Cleanup(func() { workUnitName = orig })
	root := workUnitTree()
	root.SetArgs([]string{"-w"})
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	if err := root.Execute(); err != nil {
		t.Fatalf("first Execute: %v", err)
	}
	resetAgentFlagChanged(root)
	root.SetArgs(nil)
	if err := root.Execute(); err != nil {
		t.Fatalf("second Execute: %v", err)
	}
	if workUnitName != "" {
		t.Errorf("workUnitName = %q after a second Execute without -w", workUnitName)
	}
}

func TestSessionOptionsFromFlagsWorkUnit(t *testing.T) {
	orig := workUnitName
	t.Cleanup(func() { workUnitName = orig })

	workUnitName = workUnitAutoName
	if got := sessionOptionsFromFlags().WorkUnitName; got != workUnitAutoName {
		t.Errorf("WorkUnitName = %q, want %q", got, workUnitAutoName)
	}
	workUnitName = "wu-named"
	if got := sessionOptionsFromFlags().WorkUnitName; got != "wu-named" {
		t.Errorf("WorkUnitName = %q, want wu-named", got)
	}
	workUnitName = ""
	if got := sessionOptionsFromFlags().WorkUnitName; got != "" {
		t.Errorf("WorkUnitName = %q, want empty", got)
	}
}

func TestWorkUnitIsAnAgentFlag(t *testing.T) {
	for _, name := range agentFlagNames {
		if name == "work-unit" {
			return
		}
	}
	t.Error("work-unit must be in agentFlagNames or non-agent commands would silently accept it")
}
