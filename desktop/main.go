// Command yaah-desktop is the Wails v3 shell (ADR-001). The frontend is
// the embedded Vite build of desktop/frontend; the agent engine is driven
// through per-workspace `yaah acp serve` sidecars managed by
// services.WorkspaceService.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"

	"github.com/goatherdai/yaah/desktop/services"
	"github.com/goatherdai/yaah/internal/jsonrpc"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed assets/yaah.png
var applicationIcon []byte

// eventPrefix scopes every sidecar notification to its workspace; the
// frontend subscribes to eventPrefix + workspace ID.
const eventPrefix = "yaah:stream:"

// DesktopBridge is the frontend-facing service: a thin, JSON-friendly
// wrapper over services.WorkspaceService. Wails binds every exported
// method; the frontend calls them as
// Call.ByName("main.DesktopBridge.<Method>", ...).
type DesktopBridge struct {
	svc          *services.WorkspaceService
	acp          *services.ACPClient
	registry     *services.WorkspaceRegistry
	terms        *services.TerminalService
	credentials  *services.ProviderCredentialService
	models       *services.ProviderModelService
	credentialMu sync.RWMutex
	configMu     sync.Mutex
	window       application.Window
	ctx          context.Context
}

// ServiceStartup captures the application context; sidecar lifetimes are
// bounded by it, so quitting the app tears every workspace down.
func (b *DesktopBridge) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	b.ctx = ctx
	return nil
}

// ServiceShutdown stops every sidecar and terminal when the app quits.
func (b *DesktopBridge) ServiceShutdown() error {
	b.svc.StopAll()
	if b.terms != nil {
		b.terms.CloseAll()
	}
	return nil
}

// OpenWorkspace spawns a sidecar for dir under workspaceID. It is
// idempotent: an already-running workspace is left untouched.
func (b *DesktopBridge) OpenWorkspace(workspaceID, dir string) error {
	if b.ctx == nil {
		return errors.New("desktop service not started")
	}
	if b.svc.Running(workspaceID) {
		return nil
	}
	bin, err := services.ResolveYaahBinary()
	if err != nil {
		return err
	}
	expanded, err := services.ExpandHome(dir)
	if err != nil {
		return err
	}
	if expanded == "" {
		return errors.New("workspace directory is required")
	}
	return b.svc.Start(b.ctx, workspaceID, expanded, bin)
}

// CloseWorkspace gracefully stops the workspace's sidecar and closes any
// terminal processes opened for that workspace.
func (b *DesktopBridge) CloseWorkspace(workspaceID string) error {
	if b.terms != nil {
		for _, ws := range b.registry.List() {
			if ws.ID == workspaceID {
				b.terms.CloseForWorkspace(ws.Path)
				break
			}
		}
	}
	return b.svc.Stop(workspaceID)
}

// WorkspaceRunning reports whether the workspace's sidecar is live.
func (b *DesktopBridge) WorkspaceRunning(workspaceID string) bool {
	return b.svc.Running(workspaceID)
}

// ListWorkspaces returns the persisted workspace registry.
func (b *DesktopBridge) ListWorkspaces() []services.Workspace {
	return b.registry.List()
}

// GetTheme resolves the yaah config `theme:` selection for the renderer so the
// desktop's accent and appearance can match the TUI's chosen look.
func (b *DesktopBridge) GetTheme() (services.ThemeInfo, error) {
	path, err := services.YaahConfigPath()
	if err != nil {
		return services.ThemeInfo{}, err
	}
	return services.LoadThemeInfo(path)
}

// AddWorkspace registers a folder in the workspace registry.
func (b *DesktopBridge) AddWorkspace(dir string) (services.Workspace, error) {
	return b.registry.Add(dir)
}

// RemoveWorkspace stops any live sidecar for the workspace and removes it
// from the registry.
func (b *DesktopBridge) RemoveWorkspace(workspaceID string) error {
	_ = b.CloseWorkspace(workspaceID)
	return b.registry.Remove(workspaceID)
}

// PickWorkspaceDirectory opens the native folder picker and returns the
// selected directory, or an empty string when the user cancels.
func (b *DesktopBridge) PickWorkspaceDirectory() (string, error) {
	app := application.Get()
	if app == nil || app.Dialog == nil {
		return "", errors.New("application not ready")
	}
	window := b.window
	if window == nil {
		window = app.Window.Current()
	}
	return app.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		CanChooseDirectories: true,
		CanChooseFiles:       false,
		CanCreateDirectories: true,
		Window:               window,
		Title:                "Choose workspace folder",
		ButtonText:           "Select folder",
	}).PromptForSingleSelection()
}

var errNotStarted = errors.New("desktop service not started")

func (b *DesktopBridge) SessionList(workspaceID, cwd, cursor string) (services.SessionListResult, error) {
	if b.ctx == nil {
		return services.SessionListResult{}, errNotStarted
	}
	return b.acp.SessionList(b.ctx, workspaceID, cwd, cursor)
}

func (b *DesktopBridge) SessionNew(workspaceID, cwd string) (services.SessionNewResult, error) {
	if b.ctx == nil {
		return services.SessionNewResult{}, errNotStarted
	}
	return b.acp.SessionNew(b.ctx, workspaceID, cwd, nil)
}

func (b *DesktopBridge) SessionLoad(workspaceID, sessionID, cwd string) (services.SessionLoadResult, error) {
	if b.ctx == nil {
		return services.SessionLoadResult{}, errNotStarted
	}
	return b.acp.SessionLoad(b.ctx, workspaceID, sessionID, cwd)
}

func (b *DesktopBridge) SessionResume(workspaceID, sessionID, cwd string) (services.SessionLoadResult, error) {
	if b.ctx == nil {
		return services.SessionLoadResult{}, errNotStarted
	}
	return b.acp.SessionResume(b.ctx, workspaceID, sessionID, cwd)
}

func (b *DesktopBridge) SessionPrompt(workspaceID, sessionID, text string) (services.PromptResult, error) {
	if b.ctx == nil {
		return services.PromptResult{}, errNotStarted
	}
	b.credentialMu.RLock()
	defer b.credentialMu.RUnlock()
	return b.acp.SessionPrompt(b.ctx, workspaceID, sessionID, text)
}

func (b *DesktopBridge) SessionCancel(workspaceID, sessionID string) error {
	return b.acp.SessionCancel(context.Background(), workspaceID, sessionID)
}

func (b *DesktopBridge) SessionCompact(workspaceID, sessionID string) error {
	if b.ctx == nil {
		return errNotStarted
	}
	return b.acp.SessionCompact(b.ctx, workspaceID, sessionID)
}

func (b *DesktopBridge) SessionSteer(workspaceID, sessionID, text string) (services.QueuedResult, error) {
	if b.ctx == nil {
		return services.QueuedResult{}, errNotStarted
	}
	return b.acp.SessionSteer(b.ctx, workspaceID, sessionID, text)
}

func (b *DesktopBridge) SessionFollowUp(workspaceID, sessionID, text string) (services.QueuedResult, error) {
	if b.ctx == nil {
		return services.QueuedResult{}, errNotStarted
	}
	return b.acp.SessionFollowUp(b.ctx, workspaceID, sessionID, text)
}

func (b *DesktopBridge) SessionMoveQueued(workspaceID, sessionID, queuedID, kind string) (services.MovedResult, error) {
	if b.ctx == nil {
		return services.MovedResult{}, errNotStarted
	}
	return b.acp.SessionMoveQueued(b.ctx, workspaceID, sessionID, queuedID, kind)
}

func (b *DesktopBridge) SessionUnqueue(workspaceID, sessionID, queuedID string) (services.UnqueuedResult, error) {
	if b.ctx == nil {
		return services.UnqueuedResult{}, errNotStarted
	}
	return b.acp.SessionUnqueue(b.ctx, workspaceID, sessionID, queuedID)
}

func (b *DesktopBridge) SessionClose(workspaceID, sessionID string) error {
	if b.ctx == nil {
		return errNotStarted
	}
	return b.acp.SessionClose(b.ctx, workspaceID, sessionID)
}

func (b *DesktopBridge) SessionDelete(workspaceID, sessionID string) error {
	if b.ctx == nil {
		return errNotStarted
	}
	return b.acp.SessionDelete(b.ctx, workspaceID, sessionID)
}

func (b *DesktopBridge) SetConfigOption(workspaceID, sessionID, configID, value string) ([]services.ConfigOption, error) {
	if b.ctx == nil {
		return nil, errNotStarted
	}
	return b.acp.SetConfigOption(b.ctx, workspaceID, sessionID, configID, value)
}

// rawRequestID accepts the JSON spelling of the request id the renderer
// received (number or string) and echoes it unchanged on the wire.
func rawRequestID(id string) json.RawMessage {
	if json.Valid([]byte(id)) {
		return json.RawMessage(id)
	}
	raw, _ := json.Marshal(id)
	return raw
}

func (b *DesktopBridge) ListStoredSessions(cwd string) ([]services.StoredSession, error) {
	path, err := services.DefaultStateDBPath()
	if err != nil {
		return nil, err
	}
	return services.ListStoredSessions(path, cwd)
}

func (b *DesktopBridge) StoredSessionMessages(sessionID string) ([]services.StoredMessage, error) {
	path, err := services.DefaultStateDBPath()
	if err != nil {
		return nil, err
	}
	return services.StoredSessionMessages(path, sessionID)
}

func (b *DesktopBridge) LoadWorkflowGraph(path string) (services.WorkflowGraph, error) {
	return services.LoadWorkflowGraph(path)
}

func (b *DesktopBridge) ListTraceRecords(limit int) ([]services.TraceRecord, error) {
	path, err := services.DefaultTraceDBPath()
	if err != nil {
		return nil, err
	}
	return services.ListTraceRecords(path, limit)
}

func (b *DesktopBridge) ListSupervisionRecords(limit int) ([]services.TraceRecord, error) {
	path, err := services.DefaultTraceDBPath()
	if err != nil {
		return nil, err
	}
	return services.ListSupervisionRecords(path, limit)
}

func (b *DesktopBridge) OpenExternalURL(raw string) error {
	cleaned, err := services.ValidateExternalURL(raw)
	if err != nil {
		return err
	}
	app := application.Get()
	if app == nil || app.Browser == nil {
		return errors.New("application not ready")
	}
	return app.Browser.OpenURL(cleaned)
}

func (b *DesktopBridge) TerminalCreate(cwd string, cols, rows int) (string, error) {
	if b.ctx == nil || b.terms == nil {
		return "", errNotStarted
	}
	return b.terms.Create(cwd, cols, rows)
}

func (b *DesktopBridge) TerminalWrite(id, data string) error {
	if b.terms == nil {
		return errNotStarted
	}
	return b.terms.Write(id, data)
}

func (b *DesktopBridge) TerminalResize(id string, cols, rows int) error {
	if b.terms == nil {
		return errNotStarted
	}
	return b.terms.Resize(id, cols, rows)
}

func (b *DesktopBridge) TerminalClose(id string) error {
	if b.terms == nil {
		return errNotStarted
	}
	return b.terms.Close(id)
}

func (b *DesktopBridge) GitStatus(cwd string) (services.GitStatusResult, error) {
	return services.GitStatus(cwd)
}

func (b *DesktopBridge) GitDiff(cwd, path string, staged bool) (string, error) {
	return services.GitDiff(cwd, path, staged)
}

func (b *DesktopBridge) GitStage(cwd string, paths []string) error {
	return services.GitStage(cwd, paths)
}

func (b *DesktopBridge) GitUnstage(cwd string, paths []string) error {
	return services.GitUnstage(cwd, paths)
}

func (b *DesktopBridge) GitCommit(cwd, message string) error {
	return services.GitCommit(cwd, message)
}

func (b *DesktopBridge) GitLog(cwd string, limit int) ([]services.GitLogEntry, error) {
	return services.GitLog(cwd, limit)
}

func (b *DesktopBridge) GitBranches(cwd string) ([]services.GitBranch, error) {
	return services.GitBranches(cwd)
}

func (b *DesktopBridge) ListFiles(root string) (services.FileList, error) {
	return services.ListFiles(root)
}

func (b *DesktopBridge) ReadWorkspaceFile(root, relPath string) (services.FileContent, error) {
	return services.ReadWorkspaceFile(root, relPath)
}

// ListMCPServers returns the MCP servers configured in the user's yaah
// config file (display-safe fields only; secrets are omitted).
func (b *DesktopBridge) ListMCPServers() ([]services.MCPServerInfo, error) {
	path, err := services.YaahConfigPath()
	if err != nil {
		return nil, err
	}
	return services.LoadMCPServers(path)
}

// ListProviderCredentials returns display-safe provider credential status.
func (b *DesktopBridge) ListProviderCredentials() ([]services.ProviderCredentialInfo, error) {
	if b.credentials == nil {
		return nil, errNotStarted
	}
	return b.credentials.List()
}

// ListProviderModels returns the model names the Settings dialog offers for
// one provider: the config-declared models: override when present, otherwise
// a live listing from the provider's /models endpoint (cached briefly).
// Unknown providers and providers without a credential return an empty list;
// the renderer falls back to the models declared in the form being edited.
func (b *DesktopBridge) ListProviderModels(provider string) ([]string, error) {
	if b.ctx == nil || b.models == nil {
		return nil, errNotStarted
	}
	ctx, cancel := context.WithTimeout(b.ctx, services.ProviderModelsCallTimeout)
	defer cancel()
	names, err := b.models.ListProviderModels(ctx, provider)
	if err != nil {
		return nil, err
	}
	if names == nil {
		names = []string{}
	}
	return names, nil
}

// ConfigEditorBridgeResult is the save response plus the post-restart state
// the renderer needs to refresh its form without a second read race.
type ConfigEditorBridgeResult struct {
	Path       string                      `json:"path"`
	BackupPath string                      `json:"backup_path"`
	Digest     string                      `json:"digest"`
	Restarted  int                         `json:"restarted"`
	Snapshot   *services.ConfigEditorState `json:"snapshot,omitempty"`
	Warning    string                      `json:"warning,omitempty"`
}

// GetConfigEditor returns the secret-free, guided-editable config snapshot.
func (b *DesktopBridge) GetConfigEditor() (services.ConfigEditorState, error) {
	if b.ctx == nil {
		return services.ConfigEditorState{}, errNotStarted
	}
	b.configMu.Lock()
	defer b.configMu.Unlock()
	path, err := services.YaahConfigPath()
	if err != nil {
		return services.ConfigEditorState{}, err
	}
	return services.LoadConfigEditor(path)
}

// SaveConfigEditor validates and atomically saves guided config changes, then
// restarts running workspaces so their sidecars pick up the new configuration.
func (b *DesktopBridge) SaveConfigEditor(input services.ConfigEditorInput) (ConfigEditorBridgeResult, error) {
	if b.ctx == nil {
		return ConfigEditorBridgeResult{}, errNotStarted
	}
	b.configMu.Lock()
	defer b.configMu.Unlock()
	path, err := services.YaahConfigPath()
	if err != nil {
		return ConfigEditorBridgeResult{}, err
	}
	result, err := services.SaveConfigEditor(path, input)
	if err != nil {
		return ConfigEditorBridgeResult{}, err
	}
	restarted, restartErr := b.restartRunningWorkspaces()
	snapshot, loadErr := services.LoadConfigEditor(path)
	out := ConfigEditorBridgeResult{
		Path: result.Path, BackupPath: result.BackupPath, Digest: result.Digest,
		Restarted: restarted,
	}
	// The config is already committed at this point. Return its fresh snapshot
	// even when a follow-up fails so the renderer never retries with a stale
	// digest; the warning tells the user what still needs attention.
	if loadErr != nil {
		// Keep the committed identity at the top level even when the snapshot
		// cannot be read; the renderer retains its form and offers Reload from disk.
		out.Warning = fmt.Sprintf("Config saved, but reload failed: %v. Reload from disk before editing again.", loadErr)
		return out, nil
	}
	out.Snapshot = &snapshot
	if restartErr != nil {
		out.Warning = fmt.Sprintf("Config saved, but workspace restart failed: %v", restartErr)
	}
	return out, nil
}

func restartRunningWorkspaces(
	workspaces []services.Workspace,
	running func(string) bool,
	stop func(string) error,
	open func(services.Workspace) error,
) (int, error) {
	var stopped []services.Workspace
	var errs []error
	for _, workspace := range workspaces {
		if !running(workspace.ID) {
			continue
		}
		if err := stop(workspace.ID); err != nil {
			errs = append(errs, fmt.Errorf("stop workspace %q: %w", workspace.ID, err))
		}
		stopped = append(stopped, workspace)
	}
	restarted := 0
	for _, workspace := range stopped {
		if err := open(workspace); err != nil {
			errs = append(errs, fmt.Errorf("restart workspace %q: %w", workspace.ID, err))
			continue
		}
		restarted++
	}
	return restarted, errors.Join(errs...)
}

func (b *DesktopBridge) restartRunningWorkspaces() (int, error) {
	return restartRunningWorkspaces(b.registry.List(), b.svc.Running, b.svc.Stop, func(workspace services.Workspace) error {
		return b.OpenWorkspace(workspace.ID, workspace.Path)
	})
}

func (b *DesktopBridge) mutateProviderCredential(action func() error, verb string) (int, error) {
	if b.ctx == nil || b.credentials == nil {
		return 0, errNotStarted
	}
	b.credentialMu.Lock()
	defer b.credentialMu.Unlock()
	if err := action(); err != nil {
		return 0, err
	}
	restarted, err := b.restartRunningWorkspaces()
	if err != nil {
		return restarted, fmt.Errorf("credential %s, but workspace restart failed: %w", verb, err)
	}
	return restarted, nil
}

func (b *DesktopBridge) SetProviderCredential(provider, secret string) (int, error) {
	return b.mutateProviderCredential(func() error {
		return b.credentials.Set(provider, secret)
	}, "saved")
}

func (b *DesktopBridge) DeleteProviderCredential(provider string) (int, error) {
	return b.mutateProviderCredential(func() error {
		return b.credentials.Delete(provider)
	}, "deleted")
}

func (b *DesktopBridge) ListWorkflows(workspaceID, cwd string) (services.WorkflowListResult, error) {
	if b.ctx == nil {
		return services.WorkflowListResult{}, errNotStarted
	}
	return b.acp.WorkflowList(b.ctx, workspaceID, cwd)
}

func (b *DesktopBridge) RespondPermission(workspaceID, requestID, optionID string) error {
	return b.acp.RespondPermission(workspaceID, rawRequestID(requestID), optionID)
}

func (b *DesktopBridge) RespondElicitation(workspaceID, requestID, action, contentJSON string) error {
	var content json.RawMessage
	if contentJSON != "" {
		content = json.RawMessage(contentJSON)
	}
	return b.acp.RespondElicitation(workspaceID, rawRequestID(requestID), action, content)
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
	registryPath, err := services.DefaultRegistryPath()
	if err != nil {
		log.Fatalf("workspace registry path: %v", err)
	}
	registry, err := services.NewWorkspaceRegistry(registryPath)
	if err != nil {
		log.Fatalf("workspace registry: %v", err)
	}
	configPath, err := services.YaahConfigPath()
	if err != nil {
		log.Fatalf("yaah config path: %v", err)
	}
	credentials := services.NewProviderCredentialService(configPath, nil)
	svc.SetEnvironmentResolver(credentials.Environment)
	models := services.NewProviderModelService(configPath, credentials.Environment)
	terms := services.NewTerminalService(
		func(id, data string) {
			if app != nil {
				app.Event.Emit("yaah:terminal:data", map[string]any{"id": id, "data": data})
			}
		},
		func(id string, code int) {
			if app != nil {
				app.Event.Emit("yaah:terminal:exit", map[string]any{"id": id, "code": code})
			}
		},
	)
	bridge := &DesktopBridge{
		svc:         svc,
		acp:         services.NewACPClient(svc),
		registry:    registry,
		terms:       terms,
		credentials: credentials,
		models:      models,
	}

	app = application.New(application.Options{
		Name:        "yaah",
		Description: "yaah desktop shell",
		Icon:        applicationIcon,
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

	bridge.window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "yaah desktop",
		Width:            1000,
		Height:           618,
		BackgroundColour: application.NewRGB(6, 7, 15),
		URL:              "/",
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
