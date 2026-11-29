package termcolor

import (
	"os"
	"testing"
)

func TestEnabled(t *testing.T) {
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer devNull.Close()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()

	t.Run("terminal", func(t *testing.T) {
		t.Setenv("NO_COLOR", "")
		t.Setenv("FORCE_COLOR", "")
		t.Setenv("CLICOLOR_FORCE", "")
		if !Enabled(devNull) {
			t.Error("Enabled(char device) = false, want true")
		}
	})

	t.Run("pipe", func(t *testing.T) {
		t.Setenv("NO_COLOR", "")
		t.Setenv("FORCE_COLOR", "")
		t.Setenv("CLICOLOR_FORCE", "")
		if Enabled(w) {
			t.Error("Enabled(pipe) = true, want false")
		}
	})

	t.Run("NO_COLOR wins over a terminal", func(t *testing.T) {
		t.Setenv("NO_COLOR", "1")
		t.Setenv("FORCE_COLOR", "1")
		if Enabled(devNull) {
			t.Error("Enabled with NO_COLOR = true, want false")
		}
	})

	t.Run("force on for a pipe", func(t *testing.T) {
		for _, name := range []string{"FORCE_COLOR", "CLICOLOR_FORCE"} {
			t.Run(name, func(t *testing.T) {
				t.Setenv("NO_COLOR", "")
				t.Setenv("FORCE_COLOR", "")
				t.Setenv("CLICOLOR_FORCE", "")
				t.Setenv(name, "1")
				if !Enabled(w) {
					t.Errorf("Enabled(pipe) with %s = false, want true", name)
				}
			})
		}
	})
}
