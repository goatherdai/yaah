package yaah

import (
	"strings"
	"testing"
)

func TestDeprecatedTUIMCPFlagsPointToACP(t *testing.T) {
	oldMCP, oldHTTP := tuiMCPDeprecated, tuiMCPHTTPDeprecated
	t.Cleanup(func() {
		tuiMCPDeprecated, tuiMCPHTTPDeprecated = oldMCP, oldHTTP
	})

	for _, tc := range []struct {
		name string
		mcp  bool
		http string
	}{
		{name: "stdio", mcp: true},
		{name: "http", http: "127.0.0.1:7333"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tuiMCPDeprecated, tuiMCPHTTPDeprecated = tc.mcp, tc.http
			err := refuseDeprecatedTUIFlags()
			if err == nil {
				t.Fatal("removed TUI MCP flag was accepted")
			}
			if !strings.Contains(err.Error(), "yaah acp serve") {
				t.Errorf("error = %q, want the ACP migration hint", err)
			}
			if strings.Contains(err.Error(), "yaah serve") {
				t.Errorf("error = %q, still directs callers to the removed service", err)
			}
		})
	}

	for _, name := range []string{"mcp", "mcp-http"} {
		flag := tuiCmd.Flags().Lookup(name)
		if flag == nil {
			t.Fatalf("--%s migration stub is missing", name)
		}
		if strings.Contains(flag.Usage, "yaah serve") {
			t.Errorf("--%s usage still directs callers to the removed service: %q", name, flag.Usage)
		}
	}
}
