package main

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// TestDesktopBridgeBindingContract guards the hand-written TS bindings.
// Until the wails3 generator is available, a bridge method can drift from
// frontend/bindings/desktopbridge.ts without any compiler error; this test
// compares the two sides in both directions.
func TestDesktopBridgeBindingContract(t *testing.T) {
	data, err := os.ReadFile("frontend/bindings/desktopbridge.ts")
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
		t.Fatal("no DesktopBridge bindings found in frontend/bindings/desktopbridge.ts")
	}
	for _, match := range targets {
		if _, ok := bridge.MethodByName(match[1]); !ok {
			t.Errorf("binding targets DesktopBridge.%s, which does not exist", match[1])
		}
	}
}
