package yaah

import (
	"os"

	"github.com/goatherdai/yaah/internal/doctor"
	"github.com/spf13/cobra"
)

// doctorCmd runs diagnostic checks on the yaah installation.
var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Diagnose config, environment, and system health",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		// Per-role dispatch-world checks need the role profiles (output
		// lane, tool belt), and doctor does not otherwise build a session.
		// The registry is built for the process cwd and installed as the
		// CLI's default (the one install point); doctor reads it through
		// the process-wide accessors like the other view layers.
		cwd, _ := os.Getwd()
		installDefaultRoleRegistry(cwd)

		checks := doctor.RunChecks(doctor.Options{DirectiveOverrides: sessionOptionsFromFlags().DirectiveOverrides})
		for _, c := range checks {
			cmd.Printf("  [%s]  %s\n", doctor.StatusLabel(c.Status), c.Label)
			if c.Detail != "" {
				cmd.Printf("         %s\n", doctor.DimText(c.Detail))
			}
		}

		cmd.Println()
		if doctor.AllOK(checks) {
			cmd.Println(doctor.GreenText("All checks passed. yaah is ready."))
		} else {
			cmd.Println(doctor.YellowText("Some checks need attention."))
		}

		return nil
	},
}

func init() {
	rootCmd.AddCommand(doctorCmd)
}
