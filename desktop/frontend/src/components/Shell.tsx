import { useEffect } from "react";
import { elicitationOptions } from "../lib/elicitation";
import { DEFAULT_ZOOM_LEVEL } from "../lib/transcript-zoom";
import { useActions, useConversation, useWorkbench } from "../state/workbench";
import { ChatPane } from "./ChatPane";
import { ElicitationDialog } from "./ElicitationDialog";
import { PanelHost } from "./PanelHost";
import { PermissionDialog } from "./PermissionDialog";
import { SettingsPanel } from "./SettingsPanel";
import { WorkspaceSidebar } from "./WorkspaceSidebar";

export function Shell() {
  const {
    workspaces,
    activeWorkspace,
    activeSessionId,
    mcpServers,
    mcpError,
    providerCredentials,
    providerCredentialError,
    sessionFlags,
    overlays,
  } = useWorkbench();
  const { conversation } = useConversation();
  const actions = useActions();

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key === ",") {
        event.preventDefault();
        if (overlays.settings) actions.closeSettings();
        else actions.openSettings();
        return;
      }
      // Transcript zoom, mirroring the TUI's ctrl+g/ctrl+n stepping. The
      // Shift variants stay clear of the browser's own Cmd+/- zoom.
      if ((event.metaKey || event.ctrlKey) && event.shiftKey) {
        if (event.key === "=" || event.key === "+") {
          event.preventDefault();
          actions.stepZoom(1);
        } else if (event.key === "-" || event.key === "_") {
          event.preventDefault();
          actions.stepZoom(-1);
        } else if (event.key === "0" || event.key === ")") {
          event.preventDefault();
          actions.setZoom(DEFAULT_ZOOM_LEVEL);
        }
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [actions, overlays.settings]);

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
