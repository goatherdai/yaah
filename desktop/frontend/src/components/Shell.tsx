import { useEffect, useMemo } from "react";
import { elicitationOptions } from "../lib/elicitation";
import { useActions, useConversation, useWorkbench } from "../state/workbench";
import { ChatPane } from "./ChatPane";
import { CommandPalette, type PaletteCommand } from "./CommandPalette";
import { ElicitationDialog } from "./ElicitationDialog";
import { PanelHost } from "./PanelHost";
import { PermissionDialog } from "./PermissionDialog";
import { SettingsPanel } from "./SettingsPanel";
import { TextPromptDialog } from "./TextPromptDialog";
import { WorkflowPicker } from "./WorkflowPicker";
import { WorkspaceSidebar } from "./WorkspaceSidebar";

export function Shell() {
  const {
    workspaces,
    activeWorkspace,
    activeWorkspaceId,
    activeSessionId,
    workflows,
    mcpServers,
    mcpError,
    providerCredentials,
    providerCredentialError,
    sessionFlags,
    overlays,
  } = useWorkbench();
  const { conversation, busy } = useConversation();
  const actions = useActions();

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        if (overlays.palette) actions.closePalette();
        else actions.openPalette();
      } else if ((e.metaKey || e.ctrlKey) && e.key === ",") {
        e.preventDefault();
        if (overlays.settings) actions.closeSettings();
        else actions.openSettings();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [actions, overlays.palette, overlays.settings]);

  const paletteCommands = useMemo<PaletteCommand[]>(() => {
    const run = (action: () => void) => () => {
      actions.closePalette();
      action();
    };
    return [
      ...(activeWorkspace
        ? [{ id: "new-session", title: "New session", onSelect: run(() => void actions.newSession()) }]
        : []),
      ...(activeWorkspace && activeSessionId
        ? [
            {
              id: "compact",
              title: "Compact context",
              hint: "TUI :compact",
              onSelect: run(() => void actions.compactContext()),
            },
          ]
        : []),
      ...(busy && activeSessionId
        ? [
            {
              id: "steer",
              title: "Steer current turn…",
              hint: "TUI :steer",
              onSelect: run(() => actions.openTextPrompt("steer")),
            },
            {
              id: "followup",
              title: "Queue follow-up…",
              hint: "TUI :followup",
              onSelect: run(() => actions.openTextPrompt("followup")),
            },
            {
              id: "stop-turn",
              title: "Stop current turn",
              hint: "TUI :stop",
              onSelect: run(() => void actions.cancel()),
            },
          ]
        : []),
      ...(activeWorkspace
        ? [{ id: "workflows", title: "Run workflow…", onSelect: run(actions.openWorkflowPicker) }]
        : []),
      {
        id: "settings",
        title: "Open settings",
        hint: "⌘,",
        onSelect: run(actions.openSettings),
      },
      ...workspaces
        .filter((workspace) => workspace.id !== activeWorkspaceId)
        .map((workspace) => ({
          id: `switch-${workspace.id}`,
          title: `Switch workspace: ${workspace.name}`,
          hint: workspace.path,
          onSelect: run(() => void actions.activateWorkspace(workspace)),
        })),
    ];
  }, [actions, activeWorkspace, activeSessionId, activeWorkspaceId, busy, workspaces]);

  return (
    <div className="flex h-screen overflow-hidden bg-canvas text-slate-200 antialiased">
      <WorkspaceSidebar />
      <ChatPane />
      <PanelHost />

      {conversation.permission && (
        <PermissionDialog
          options={conversation.permission.options}
          toolTitle={conversation.permission.toolCall?.title}
          onChoose={(optionId) => void actions.choosePermission(optionId)}
        />
      )}
      {conversation.elicitation && (
        <ElicitationDialog
          message={conversation.elicitation.message}
          options={elicitationOptions(conversation.elicitation.schema)}
          onAnswer={(answer) => void actions.answerElicitation(answer)}
          onCancel={() => void actions.cancelElicitation()}
        />
      )}
      {/* Dismissible dialogs stay mounted while closed so Radix can restore
          focus to the element that opened them. */}
      <CommandPalette
        open={overlays.palette}
        commands={paletteCommands}
        skills={conversation.availableCommands}
        onSelectSkill={actions.selectSkill}
        onClose={actions.closePalette}
      />
      <WorkflowPicker
        open={overlays.workflows}
        workflows={workflows}
        onSelect={actions.selectWorkflow}
        onClose={actions.closeWorkflowPicker}
      />
      <TextPromptDialog
        open={overlays.textPrompt !== null}
        title={overlays.textPrompt === "followup" ? "Queue follow-up" : "Steer current turn"}
        placeholder={
          overlays.textPrompt === "followup"
            ? "Message to run after the current turn…"
            : "Guidance injected into the running turn…"
        }
        onSubmit={(text) => {
          if (overlays.textPrompt) void actions.submitTextPrompt(overlays.textPrompt, text);
        }}
        onClose={actions.closeTextPrompt}
      />
      <SettingsPanel
        open={overlays.settings}
        workspaces={workspaces}
        activeWorkspace={activeWorkspace}
        hasSession={Boolean(activeSessionId)}
        configOptions={conversation.configOptions}
        mcpServers={mcpServers}
        mcpError={mcpError}
        providerCredentials={providerCredentials}
        providerCredentialError={providerCredentialError}
        credentialsBusy={Object.values(sessionFlags).some((flags) => flags.running)}
        onSaveProviderCredential={actions.saveProviderCredential}
        onDeleteProviderCredential={actions.deleteProviderCredential}
        onConfigChange={(configId, value) => void actions.changeConfig(configId, value)}
        onClose={actions.closeSettings}
      />
    </div>
  );
}
