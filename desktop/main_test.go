package main

import (
	"bytes"
	"errors"
	"image/png"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/goatherdai/yaah/desktop/services"
)

func TestApplicationIcon(t *testing.T) {
	config, err := png.DecodeConfig(bytes.NewReader(applicationIcon))
	if err != nil {
		t.Fatalf("decode embedded application icon: %v", err)
	}
	if config.Width != 1024 || config.Height != 1024 {
		t.Fatalf("application icon is %dx%d, want 1024x1024", config.Width, config.Height)
	}
}

func TestRestartRunningWorkspaces(t *testing.T) {
	workspaces := []services.Workspace{{ID: "ws-a"}, {ID: "ws-b"}, {ID: "ws-idle"}}
	var stopped, opened []string
	restarted, err := restartRunningWorkspaces(
		workspaces,
		func(id string) bool { return id != "ws-idle" },
		func(id string) error {
			stopped = append(stopped, id)
			if id == "ws-a" {
				return errors.New("stop failed")
			}
			return nil
		},
		func(workspace services.Workspace) error {
			opened = append(opened, workspace.ID)
			if workspace.ID == "ws-b" {
				return errors.New("open failed")
			}
			return nil
		},
	)
	if restarted != 1 {
		t.Fatalf("restarted = %d, want 1", restarted)
	}
	if !reflect.DeepEqual(stopped, []string{"ws-a", "ws-b"}) {
		t.Fatalf("stopped = %v", stopped)
	}
	if !reflect.DeepEqual(opened, []string{"ws-a", "ws-b"}) {
		t.Fatalf("opened = %v", opened)
	}
	if err == nil || !strings.Contains(err.Error(), "stop failed") || !strings.Contains(err.Error(), "open failed") {
		t.Fatalf("error = %v, want both lifecycle failures", err)
	}
}

// TestDesktopBridgeBindingContract guards the generated TS bindings.
// The generator is run with `-ts -names`, so every bound method must appear
// as `Call.ByName("main.DesktopBridge.<Method>", ...)` — the wire contract the
// browser test double and e2e handlers also key on. This test compares the
// generated bindings and the Go DesktopBridge methods in both directions.
func TestDesktopBridgeBindingContract(t *testing.T) {
	data, err := os.ReadFile("frontend/bindings/github.com/goatherdai/yaah/desktop/desktopbridge.ts")
	if err != nil {
		t.Fatal(err)
	}
	bindings := string(data)
	bridge := reflect.TypeOf(&DesktopBridge{})

	// Lifecycle hooks are bound by Wails, not called from the renderer.
	lifecycle := map[string]bool{
		"ServiceStartup":  true,
		"ServiceShutdown": true,
	}

	for i := 0; i < bridge.NumMethod(); i++ {
		name := bridge.Method(i).Name
		if lifecycle[name] {
			continue
		}
		if !strings.Contains(bindings, "main.DesktopBridge."+name) {
			t.Errorf("binding missing for DesktopBridge.%s", name)
		}
	}

	targets := regexp.MustCompile(`Call\.ByName\("main\.DesktopBridge\.([A-Za-z0-9_]+)"`).FindAllStringSubmatch(bindings, -1)
	if len(targets) == 0 {
		t.Fatal("no DesktopBridge bindings found in generated desktopbridge.ts (regenerate with -names)")
	}
	for _, match := range targets {
		if _, ok := bridge.MethodByName(match[1]); !ok {
			t.Errorf("binding targets DesktopBridge.%s, which does not exist", match[1])
		}
	}
}
