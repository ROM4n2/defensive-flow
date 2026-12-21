import React, { useEffect } from "react";
import { Command } from "cmdk";
import { FolderGit2, Search, Terminal } from "lucide-react";
import type { CommandContribution, ProjectGroup } from "../types";

interface CommandPaletteProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  commands: CommandContribution[];
  projects: ProjectGroup[];
  hasProject: boolean;
  hasSession: boolean;
  onRunCommand: (commandId: string) => void;
  onSelectProject: (repo: string) => void;
}

export const CommandPalette: React.FC<CommandPaletteProps> = ({
  open,
  onOpenChange,
  commands,
  projects,
  hasProject,
  hasSession,
  onRunCommand,
  onSelectProject
}) => {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const mod = e.metaKey || e.ctrlKey;
      if (mod && (e.key.toLowerCase() === "k" || (e.shiftKey && e.key.toLowerCase() === "p"))) {
        e.preventDefault();
        onOpenChange(!open);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, onOpenChange]);

  const visibleCommands = commands.filter((cmd) => {
    if (!cmd.when || cmd.when === "always") return true;
    if (cmd.when === "hasProject") return hasProject;
    if (cmd.when === "hasSession") return hasSession;
    return true;
  });

  const grouped = new Map<string, CommandContribution[]>();
  for (const cmd of visibleCommands) {
    const cat = cmd.category || "工作台";
    const list = grouped.get(cat) ?? [];
    list.push(cmd);
    grouped.set(cat, list);
  }

  return (
    <Command.Dialog
      open={open}
      onOpenChange={onOpenChange}
      label="命令面板"
      className="cmdk-dialog"
      overlayClassName="cmdk-overlay"
      contentClassName="cmdk-content"
    >
      <div className="cmdk-input-wrap">
        <Search size={15} className="cmdk-search-icon" />
        <Command.Input
          className="cmdk-input"
          placeholder="搜索命令、设置或切换项目…（ESC 关闭）"
          autoFocus
        />
      </div>
      <Command.List className="cmdk-list">
        <Command.Empty className="cmdk-empty">未找到匹配的命令或项目</Command.Empty>

        {Array.from(grouped.entries()).map(([category, items]) => (
          <Command.Group key={category} heading={category} className="cmdk-group">
            {items.map((cmd) => (
              <Command.Item
                key={cmd.id}
                value={`${cmd.category} ${cmd.title} ${cmd.id}`}
                className="cmdk-item"
                onSelect={() => {
                  onOpenChange(false);
                  onRunCommand(cmd.id);
                }}
              >
                <span className="cmdk-item-left">
                  <Terminal size={13} className="cmdk-item-icon" />
                  <span>{cmd.title}</span>
                </span>
                {cmd.shortcut ? <kbd className="cmdk-kbd">{cmd.shortcut}</kbd> : null}
              </Command.Item>
            ))}
          </Command.Group>
        ))}

        {projects.length > 0 && (
          <Command.Group heading="切换项目" className="cmdk-group">
            {projects.map((p) => (
              <Command.Item
                key={`proj:${p.repo}`}
                value={`项目 切换 ${p.repo_name} ${p.repo}`}
                className="cmdk-item"
                onSelect={() => {
                  onOpenChange(false);
                  onSelectProject(p.repo);
                }}
              >
                <span className="cmdk-item-left">
                  <FolderGit2 size={13} className="cmdk-item-icon" />
                  <span>{p.repo_name}</span>
                </span>
                <span className="cmdk-path mono">{p.repo}</span>
              </Command.Item>
            ))}
          </Command.Group>
        )}
      </Command.List>
    </Command.Dialog>
  );
};
