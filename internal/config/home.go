package config

import "github.com/goatherdai/yaah/internal/yaahhome"

// HomeDir returns the yaah home directory ($YAAH_HOME or ~/.yaah), or ""
// when the home cannot be resolved. Callers that write state should use
// yaahhome.Dir and handle the error instead of accepting an empty home.
func HomeDir() string {
	return yaahhome.DirOrEmpty()
}
