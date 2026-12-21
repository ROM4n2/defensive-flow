import type { CommitDetail, ConfluenceCard, DiffView, WorkerDispatchCard } from "./types";

export interface CommandActions {
  addProject: () => void;
  newSessionInSelectedProject: () => void;
  openAgentsView: () => void;
  openSettings: () => void;
  exportDiag: () => void;
  openRepoTerminal: () => void;
  toggleLeft: () => void;
  toggleRight: () => void;
}

export function dispatchWorkbenchCommand(commandId: string, actions: CommandActions): void {
  switch (commandId) {
    case "project.add":
      actions.addProject();
      break;
    case "session.new":
      actions.newSessionInSelectedProject();
      break;
    case "view.agents":
      actions.openAgentsView();
      break;
    case "settings.open":
      actions.openSettings();
      break;
    case "diag.export":
      actions.exportDiag();
      break;
    case "terminal.open_repo":
      actions.openRepoTerminal();
      break;
    case "ui.toggle_left":
      actions.toggleLeft();
      break;
    case "ui.toggle_right":
      actions.toggleRight();
      break;
  }
}

export function commitDetailToDiffView(detail: CommitDetail, repo: string): DiffView {
  return {
    run_dir: repo,
    against: "commit",
    from_sha: detail.parents?.[0] ?? "",
    to_sha: detail.sha,
    files: detail.files,
    patch: detail.patch,
    truncated: detail.truncated,
    total_bytes: detail.total_bytes
  };
}

export function workerCardToDiffView(card: WorkerDispatchCard, repo: string): DiffView {
  const patch = card.patch ?? "";
  return {
    run_dir: repo,
    against: "base",
    from_sha: card.base_sha ?? "",
    to_sha: card.commit_sha ?? "",
    files: card.files ?? [],
    patch,
    truncated: Boolean(card.truncated),
    total_bytes: patch.length
  };
}

export function confluenceCardToDiffView(card: ConfluenceCard, repo: string): DiffView {
  const patch = card.patch ?? "";
  return {
    run_dir: repo,
    against: "base",
    from_sha: card.base_sha ?? "",
    to_sha: card.commit_sha ?? "",
    files: card.files ?? [],
    patch,
    truncated: Boolean(card.truncated),
    total_bytes: patch.length
  };
}
