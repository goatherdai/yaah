// Command yaah-desktop is the Wails v3 shell (ADR-001). The frontend is
// the embedded Vite build of desktop/frontend; the agent engine is driven
// through per-workspace `yaah acp serve` sidecars managed by
// services.WorkspaceService.
package main

import (
	"context"
	"embed"
	"errors"
	"log"

	"github.com/goatherdai/yaah/desktop/services"
	"github.com/goatherdai/yaah/internal/jsonrpc"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

// eventPrefix scopes every sidecar notification to its workspace; the
// frontend subscribes to eventPrefix + workspace ID.
const eventPrefix = "yaah:stream:"

// DesktopBridge is the frontend-facing service: a thin, JSON-friendly
// wrapper over services.WorkspaceService. Wails binds every exported
// method; the frontend calls them as
// Call.ByName("main.DesktopBridge.<Method>", ...).
type DesktopBridge struct {
	svc *services.WorkspaceService
	ctx context.Context
}

// ServiceStartup captures the application context; sidecar lifetimes are
// bounded by it, so quitting the app tears every workspace down.
func (b *DesktopBridge) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	b.ctx = ctx
	return nil
}

// ServiceShutdown stops every sidecar when the app quits.
func (b *DesktopBridge) ServiceShutdown() error {
	b.svc.StopAll()
	return nil
}

// OpenWorkspace spawns a sidecar for dir under workspaceID.
func (b *DesktopBridge) OpenWorkspace(workspaceID, dir string) error {
	if b.ctx == nil {
		return errors.New("desktop service not started")
	}
	bin, err := services.ResolveYaahBinary()
	if err != nil {
		return err
	}
	return b.svc.Start(b.ctx, workspaceID, dir, bin)
}

// CloseWorkspace gracefully stops the workspace's sidecar.
func (b *DesktopBridge) CloseWorkspace(workspaceID string) error {
	return b.svc.Stop(workspaceID)
}

// WorkspaceRunning reports whether the workspace's sidecar is live.
func (b *DesktopBridge) WorkspaceRunning(workspaceID string) bool {
	return b.svc.Running(workspaceID)
}

func main() {
	// The app pointer is wired after New; notifications that race app
	// creation are dropped, which is fine for a scaffold: nothing is
	// listening yet either.
	var app *application.App
	emit := func(workspaceID string, ev services.UIEvent) {
		if app != nil {
			app.Event.Emit(eventPrefix+workspaceID, ev)
		}
	}
	svc := services.NewWorkspaceService(func(workspaceID string, msg jsonrpc.Message) {
		emit(workspaceID, services.NormalizeNotification(workspaceID, msg))
	})
	svc.SetRequestHandler(func(workspaceID string, msg jsonrpc.Message) {
		emit(workspaceID, services.NormalizeRequest(workspaceID, msg))
	})
	bridge := &DesktopBridge{svc: svc}

	app = application.New(application.Options{
		Name:        "yaah",
		Description: "yaah desktop shell",
		Services: []application.Service{
			application.NewService(bridge),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "yaah",
		Width:            1000,
		Height:           618,
		BackgroundColour: application.NewRGB(6, 7, 15),
		URL:              "/",
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
