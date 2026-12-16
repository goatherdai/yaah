module github.com/goatherdai/yaah/desktop

go 1.26.3

require (
	github.com/goatherdai/yaah v0.266.1
	github.com/wailsapp/wails/v3 v3.0.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/adrg/xdg v0.5.3 // indirect
	github.com/coder/websocket v1.8.14 // indirect
	github.com/creack/pty v1.1.24 // indirect
	github.com/go-ole/go-ole v1.3.0 // indirect
	github.com/godbus/dbus/v5 v5.2.2 // indirect
	github.com/mattn/go-colorable v0.1.14 // indirect
	github.com/mattn/go-isatty v0.0.22 // indirect
	golang.org/x/sys v0.48.0 // indirect
)

// The desktop shell always builds against the tree it lives in, never a
// published tag: the replace directive makes resolution deterministic in CI
// and in plain `go build`, with no go.work required (the repo deliberately
// does not commit go.work).
replace github.com/goatherdai/yaah => ../
