import type {
  AgentEntry,
  DiffView,
  FileContentView,
  GitGraphView,
  ProjectGroup,
  WorkspaceFileEntry
} from "./types";

const DEMO_REPO = "~/code/dfs-flow";
const BASE_SHA = "e53de201a8b4c9d0e1f2a3b4c5d6e7f8091a2b3c";
const ROUND2_SHA = "9c4d7e20f1a3b5c7d9e1f3a5b7c9d1e3f5a7b9c1";
const MAIN_TIP = "1b344180c2d4e6f80a1b2c3d4e5f60718293a4b5";

export const DEMO_AGENTS: AgentEntry[] = [
  {
    profile: {
      id: "opencode-acp",
      label: "OpenCode (ACP --pure)",
      protocol: "acp",
      driver: "acp",
      command: "opencode",
      args: ["acp", "--pure"],
      roles: ["planner", "builder", "reviewer"]
    },
    builtin: true,
    available: true,
    resolved_path: "~/AppData/Roaming/npm/opencode.ps1"
  },
  {
    profile: {
      id: "codex-cli",
      label: "Codex CLI",
      protocol: "cli",
      driver: "codex",
      command: "codex",
      roles: ["planner", "builder", "reviewer"]
    },
    builtin: true,
    available: true,
    resolved_path: "~/AppData/Roaming/npm/codex.ps1"
  }
];

export const DEMO_PROJECTS: ProjectGroup[] = [
  {
    repo: DEMO_REPO,
    repo_name: "dfs-flow",
    registered: true,
    latest_activity: new Date().toISOString()
  }
];

export const DEMO_GRAPH: GitGraphView = {
  repo: DEMO_REPO,
  head_sha: MAIN_TIP,
  branch: "feat/adr0010-conversational-coordinator",
  truncated: false,
  nodes: [
    {
      sha: MAIN_TIP,
      short_sha: "1b344180",
      parents: [BASE_SHA],
      refs: ["HEAD -> feat/adr0010-conversational-coordinator"],
      author: "ROM4n2",
      subject: "refactor(m6): converge to single-track river flow architecture",
      committed_at: new Date(Date.now() - 10 * 60000).toISOString()
    },
    {
      sha: BASE_SHA,
      short_sha: "e53de201",
      parents: [],
      refs: ["origin/main"],
      author: "ROM4n2",
      subject: "feat(m5c): coordinator containment, ephemeral MCP and working-tree diff",
      committed_at: new Date(Date.now() - 60 * 60000).toISOString()
    }
  ]
};

export const DEMO_DIFF: DiffView = {
  run_dir: DEMO_REPO,
  against: "compare",
  from_sha: BASE_SHA,
  to_sha: ROUND2_SHA,
  truncated: false,
  total_bytes: 280,
  files: [{ path: "internal/app/fsutil.go", status: "A", additions: 12, deletions: 0 }],
  patch: `diff --git a/internal/app/fsutil.go b/internal/app/fsutil.go
--- /dev/null
+++ b/internal/app/fsutil.go
@@ -0,0 +1,4 @@
+package app
+
+// 演示模式占位 Diff
+func canonicalPath(path string) (string, error) { return path, nil }`
};

export const DEMO_FILE_ENTRIES: WorkspaceFileEntry[] = [
  { path: "internal/app/fsutil.go", name: "fsutil.go", is_dir: false, size: 1420, ext: ".go", kind: "code" },
  { path: "docs/roadmap.md", name: "roadmap.md", is_dir: false, size: 2480, ext: ".md", kind: "markdown" }
];

export const DEMO_FILES: Record<string, FileContentView> = {
  "repo:docs/roadmap.md": {
    scope: "repo",
    path: "docs/roadmap.md",
    name: "roadmap.md",
    kind: "markdown",
    language: "markdown",
    content: "## 演进路线图\n\nM6 已完成旧双轨退场与架构收敛。",
    total_bytes: 2480,
    truncated: false,
    binary: false
  }
};
