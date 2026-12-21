import React from "react";
import { Toaster } from "sonner";
import type {
  ExtensionCatalog,
  ProjectGroup,
  UpdateSettingsRequest,
  WorkbenchSettings
} from "../types";
import { CommandPalette } from "./CommandPalette";
import { SettingsModal } from "./SettingsModal";

interface AppOverlaysProps {
  showSettings: boolean;
  settings: WorkbenchSettings | null;
  onCloseSettings: () => void;
  onSaveSettings: (req: UpdateSettingsRequest) => Promise<void>;
  showCommandPalette: boolean;
  onChangeCommandPalette: (open: boolean) => void;
  extensions: ExtensionCatalog | null;
  projects: ProjectGroup[];
  hasProject: boolean;
  hasSession: boolean;
  onRunCommand: (commandId: string) => void;
  onSelectProject: (repo: string) => void;
  toast: string;
}

export const AppOverlays: React.FC<AppOverlaysProps> = ({
  showSettings,
  settings,
  onCloseSettings,
  onSaveSettings,
  showCommandPalette,
  onChangeCommandPalette,
  extensions,
  projects,
  hasProject,
  hasSession,
  onRunCommand,
  onSelectProject,
  toast
}) => {
  return (
    <>
      {showSettings && (
        <SettingsModal
          settings={settings}
          onClose={onCloseSettings}
          onSave={onSaveSettings}
        />
      )}

      <CommandPalette
        open={showCommandPalette}
        onOpenChange={onChangeCommandPalette}
        commands={extensions?.commands ?? []}
        projects={projects}
        hasProject={hasProject}
        hasSession={hasSession}
        onRunCommand={onRunCommand}
        onSelectProject={onSelectProject}
      />

      <Toaster position="bottom-right" richColors closeButton />
      {toast && <div className="toast">{toast}</div>}
    </>
  );
};
