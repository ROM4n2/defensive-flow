import { useCallback, useState } from "react";
import { workbenchApi } from "./api";
import { commitDetailToDiffView, confluenceCardToDiffView, workerCardToDiffView } from "./commands";
import type { DiffSourceMode } from "./components/DiffViewerTab";
import type {
  AppError,
  CommitDetail,
  ConfluenceCard,
  DiffView,
  GitGraphView,
  ProjectGroup,
  ProjectInfo,
  WorkerDispatchCard,
  WorkbenchSettings
} from "./types";

export function useProjectInspector(
  setBannerError: (err: AppError | null) => void,
  showToast: (msg: string) => void
) {
  const [projects, setProjects] = useState<ProjectGroup[]>([]);
  const [selectedRepo, setSelectedRepo] = useState("");
  const [selectedProjectInfo, setSelectedProjectInfo] = useState<ProjectInfo | null>(null);
  const [settings, setSettings] = useState<WorkbenchSettings | null>(null);
  const [loadingProjects, setLoadingProjects] = useState(false);

  const [graph, setGraph] = useState<GitGraphView | null>(null);
  const [graphLoading, setGraphLoading] = useState(false);
  const [graphError, setGraphError] = useState("");
  const [selectedCommitSHA, setSelectedCommitSHA] = useState("");

  const [diff, setDiff] = useState<DiffView | null>(null);
  const [diffLoading, setDiffLoading] = useState(false);
  const [diffError, setDiffError] = useState("");
  const [diffSourceMode, setDiffSourceMode] = useState<DiffSourceMode>("working");

  const refreshProjects = useCallback(async () => {
    setLoadingProjects(true);
    try {
      const res = await workbenchApi.listProjects("");
      if (res.result) {
        setProjects(res.result.projects ?? []);
        setSettings(res.result.settings);
      }
    } finally {
      setLoadingProjects(false);
    }
  }, []);

  const loadRepoGraph = useCallback(async (repo: string) => {
    if (!repo) return;
    setGraphLoading(true);
    setGraphError("");
    try {
      const res = await workbenchApi.readRepoGitGraph(repo, 80);
      if (res.error) {
        setGraphError(res.error.message);
        return;
      }
      if (res.graph) setGraph(res.graph);
    } finally {
      setGraphLoading(false);
    }
  }, []);

  const inspectProject = useCallback(
    async (repo: string) => {
      const [infoRes] = await Promise.all([
        workbenchApi.inspectProject(repo),
        loadRepoGraph(repo)
      ]);
      if (infoRes.project) {
        setSelectedProjectInfo(infoRes.project);
      } else if (infoRes.error) {
        setSelectedProjectInfo(null);
        setBannerError(infoRes.error);
      }
    },
    [loadRepoGraph, setBannerError]
  );

  const handleCompareCommits = useCallback(
    async (fromSHA: string, toSHA: string) => {
      if (!selectedRepo || !fromSHA || !toSHA) return;
      setDiffLoading(true);
      setDiffError("");
      try {
        const res = await workbenchApi.readRepoDiff({
          repo: selectedRepo,
          from_sha: fromSHA,
          to_sha: toSHA
        });
        if (res.error) {
          setDiffError(res.error.message || "对比提交失败");
        } else if (res.diff) {
          setDiff(res.diff);
        }
      } finally {
        setDiffLoading(false);
      }
    },
    [selectedRepo]
  );

  const handleOpenCommitInDiff = useCallback(
    (detail: CommitDetail) => {
      setDiff(commitDetailToDiffView(detail, selectedRepo));
      setDiffError("");
      setDiffSourceMode("compare");
    },
    [selectedRepo]
  );

  const handleSyncTributaryDiff = useCallback(
    (card: WorkerDispatchCard, repo: string) => {
      setDiff(workerCardToDiffView(card, repo));
      setDiffError("");
    },
    []
  );

  const handleInspectConfluenceDiff = useCallback(
    (card: ConfluenceCard, repo: string) => {
      setDiff(confluenceCardToDiffView(card, repo));
      setDiffError("");
      setDiffSourceMode("compare");
    },
    []
  );

  const handleRemoveProject = useCallback(
    async (repo: string) => {
      const res = await workbenchApi.removeProject(repo);
      if (res.error) {
        setBannerError(res.error);
        return;
      }
      if (selectedRepo.toLowerCase() === repo.toLowerCase()) {
        setSelectedRepo("");
        setSelectedProjectInfo(null);
        setGraph(null);
        setDiff(null);
      }
      showToast("已从项目列表移出（本地文件未删除）");
      void refreshProjects();
    },
    [refreshProjects, selectedRepo, setBannerError, showToast]
  );

  return {
    projects,
    setProjects,
    selectedRepo,
    setSelectedRepo,
    selectedProjectInfo,
    setSelectedProjectInfo,
    settings,
    setSettings,
    loadingProjects,
    graph,
    setGraph,
    graphLoading,
    graphError,
    selectedCommitSHA,
    setSelectedCommitSHA,
    diff,
    setDiff,
    diffLoading,
    diffError,
    setDiffError,
    diffSourceMode,
    setDiffSourceMode,
    refreshProjects,
    loadRepoGraph,
    inspectProject,
    handleCompareCommits,
    handleOpenCommitInDiff,
    handleSyncTributaryDiff,
    handleInspectConfluenceDiff,
    handleRemoveProject
  };
}
