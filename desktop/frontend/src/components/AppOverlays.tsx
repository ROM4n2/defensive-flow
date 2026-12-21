import React from "react";
import { Toaster } from "sonner";
import { NewRunModal } from "../NewRunModal";
import { DEMO_AGENTS } from "../demoData";
import type {
  AgentEntry,
  ExtensionCatalog,
  ProjectGroup,
  RunView,
  UpdateSettingsRequest,
  WorkbenchSettings
} from "../types";
import { CommandPalette } from "./CommandPalette";
import { ReturnModal } from "./ReturnModal";
import { SettingsModal } from "./SettingsModal";

interface AppOverlaysProps {
  showNewModal: boolean;
  onCloseNewModal: () => void;
  agents: AgentEntry[];
  onCreatedRun: (created: RunView) => void;
  showSettings: boolean;
  settings: WorkbenchSettings | null;
  onCloseSettings: () => void;
  onSaveSettings: (req: UpdateSettingsRequest) => Promise<void>;
  returnModal: "plan" | "candidate" | null;
  returnReason: string;
  returnStopAfter: boolean;
  busyAction: boolean;
  onChangeReturnReason: (reason: string) => void;
  onChangeReturnStopAfter: (stopAfter: boolean) => void;
  onCloseReturnModal: () => void;
  onSubmitReturn: () => void;
  showCommandPalette: boolean;
  onChangeCommandPalette: (open: boolean) => void;
  extensions: ExtensionCatalog | null;
  projects: ProjectGroup[];
  hasProject: boolean;
  hasRun: boolean;
  onRunCommand: (commandId: string) => void;
  onSelectProject: (repo: string) => void;
  toast: string;
}

export const AppOverlays: React.FC<AppOverlaysProps> = ({
  showNewModal,
  onCloseNewModal,
  agents,
  onCreatedRun,
  showSettings,
  settings,
  onCloseSettings,
  onSaveSettings,
  returnModal,
  returnReason,
  returnStopAfter,
  busyAction,
  onChangeReturnReason,
  onChangeReturnStopAfter,
  onCloseReturnModal,
  onSubmitReturn,
  showCommandPalette,
  onChangeCommandPalette,
  extensions,
  projects,
  hasProject,
  hasRun,
  onRunCommand,
  onSelectProject,
  toast
}) => {
  return (
    <>
      {showNewModal && (
        <NewRunModal
          onClose={onCloseNewModal}
          demoAgents={agents.length > 0 ? agents : DEMO_AGENTS}
          onCreated={onCreatedRun}
        />
      )}

      {showSettings && (
        <SettingsModal
          settings={settings}
          onClose={onCloseSettings}
          onSave={onSaveSettings}
        />
      )}

      {returnModal && (
        <ReturnModal
          kind={returnModal}
          reason={returnReason}
          stopAfter={returnStopAfter}
          busy={busyAction}
          onChangeReason={onChangeReturnReason}
          onChangeStopAfter={onChangeReturnStopAfter}
          onClose={onCloseReturnModal}
          onSubmit={onSubmitReturn}
        />
      )}

      <CommandPalette
        open={showCommandPalette}
        onOpenChange={onChangeCommandPalette}
        commands={extensions?.commands ?? []}
        projects={projects}
        hasProject={hasProject}
        hasRun={hasRun}
        onRunCommand={onRunCommand}
        onSelectProject={onSelectProject}
      />

      <Toaster position="bottom-right" richColors closeButton />
      {toast && <div className="toast">{toast}</div>}
    </>
  );
};
