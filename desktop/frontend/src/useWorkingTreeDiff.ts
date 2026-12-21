import { useCallback, useEffect, useRef, useState } from "react";
import { toast as sonnerToast } from "sonner";
import { onTributaryUpdatedEvent, workbenchApi } from "./api";
import type { WorkingTreeDiffResult } from "./types";

export interface WorkingTreeDiffState {
  wtDiff: WorkingTreeDiffResult | null;
  wtLoading: boolean;
  wtError: string;
  discardingPath: string;
  lastRefreshedAt: string;
  refreshWorkingTree: () => Promise<void>;
  discardFile: (relPath: string) => Promise<boolean>;
}

function formatClock(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

/**
 * 独立管理主工作区或当前活跃支流 Worktree 未提交改动 Diff 的拉取与单文件安全回滚，
 * 监听支流状态更新自动触发刷新并记录同步时间戳（ADR-0012 Working-Tree-First）。
 */
export function useWorkingTreeDiff(
  repo: string,
  enabled: boolean,
  refreshNonce: number,
  onRepoMutation?: () => void
): WorkingTreeDiffState {
  const [wtDiff, setWtDiff] = useState<WorkingTreeDiffResult | null>(null);
  const [wtLoading, setWtLoading] = useState(false);
  const [wtError, setWtError] = useState("");
  const [discardingPath, setDiscardingPath] = useState("");
  const [lastRefreshedAt, setLastRefreshedAt] = useState("");
  const mutationCbRef = useRef(onRepoMutation);
  mutationCbRef.current = onRepoMutation;

  const refreshWorkingTree = useCallback(async () => {
    if (!enabled || !repo) {
      setWtDiff(null);
      setWtError("");
      return;
    }
    setWtLoading(true);
    try {
      const res = await workbenchApi.readWorkingTreeDiff({ repo });
      if (res.error) {
        setWtError(res.error.message || "读取工作区未提交改动失败");
      } else if (res.diff) {
        setWtDiff(res.diff);
        setWtError("");
        setLastRefreshedAt(formatClock(new Date()));
      }
    } finally {
      setWtLoading(false);
    }
  }, [enabled, repo]);

  useEffect(() => {
    void refreshWorkingTree();
  }, [refreshWorkingTree, refreshNonce]);

  useEffect(() => {
    if (!enabled) return;
    const off = onTributaryUpdatedEvent((tv) => {
      const st = tv?.tributary?.status;
      if (st && st !== "running") {
        void refreshWorkingTree();
        mutationCbRef.current?.();
      }
    });
    return () => {
      off();
    };
  }, [enabled, refreshWorkingTree]);

  const discardFile = useCallback(
    async (relPath: string) => {
      if (!enabled || !repo || !relPath || discardingPath) return false;
      const confirmed = window.confirm(`确认放弃未提交改动？\n\n${relPath}\n\n此操作将还原该文件（或移除未跟踪文件），且不可撤销。`);
      if (!confirmed) return false;
      setDiscardingPath(relPath);
      const tid = sonnerToast.loading(`正在回滚 ${relPath}…`);
      try {
        const res = await workbenchApi.discardWorkingTreeFile({ repo, path: relPath });
        if (res.error) {
          sonnerToast.error(res.error.message || "回滚失败", { id: tid });
          return false;
        }
        if (res.diff) {
          setWtDiff(res.diff);
          setWtError("");
          setLastRefreshedAt(formatClock(new Date()));
        } else {
          await refreshWorkingTree();
        }
        sonnerToast.success(`已放弃改动：${relPath}`, { id: tid });
        return true;
      } finally {
        setDiscardingPath("");
      }
    },
    [enabled, repo, discardingPath, refreshWorkingTree]
  );

  return {
    wtDiff,
    wtLoading,
    wtError,
    discardingPath,
    lastRefreshedAt,
    refreshWorkingTree,
    discardFile
  };
}
