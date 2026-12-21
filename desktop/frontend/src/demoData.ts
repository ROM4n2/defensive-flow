import type {
  AgentEntry,
  DialogueMessage,
  DiffView,
  FileContentView,
  GitGraphView,
  ProjectGroup,
  RunArtifactsResult,
  RunView,
  StreamEvent,
  WorkspaceFileEntry
} from "./types";

const DEMO_RUN_DIR = "demo://dfs-flow/wb-path-guard";
const DEMO_REPO = "~/code/dfs-flow";
const BASE_SHA = "e53de201a8b4c9d0e1f2a3b4c5d6e7f8091a2b3c";
const ROUND1_SHA = "4a7c12d9b8e0f1a2c3d4e5f60718293a4b5c6d7e";
const ROUND2_SHA = "9c4d7e20f1a3b5c7d9e1f3a5b7c9d1e3f5a7b9c1";
const MAIN_TIP = "1b344180c2d4e6f80a1b2c3d4e5f60718293a4b5";

const ARCH_SVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 460 200" width="460" height="200">
  <rect width="460" height="200" fill="#F7F3EA"/>
  <rect x="20" y="20" width="124" height="46" rx="8" fill="#FFFDF9" stroke="#2F6F6D" stroke-width="1.6"/>
  <text x="82" y="40" text-anchor="middle" font-family="sans-serif" font-size="12" font-weight="600" fill="#23221F">desktop/frontend</text>
  <text x="82" y="56" text-anchor="middle" font-family="sans-serif" font-size="10" fill="#867E72">React 19 + Wails v3</text>
  <rect x="168" y="20" width="124" height="46" rx="8" fill="#FFFDF9" stroke="#2F6F6D" stroke-width="1.6"/>
  <text x="230" y="40" text-anchor="middle" font-family="sans-serif" font-size="12" font-weight="600" fill="#23221F">desktop/bridge</text>
  <text x="230" y="56" text-anchor="middle" font-family="sans-serif" font-size="10" fill="#867E72">Thin RPC Adapter</text>
  <rect x="316" y="20" width="124" height="46" rx="8" fill="#FFFDF9" stroke="#A23B30" stroke-width="1.6"/>
  <text x="378" y="40" text-anchor="middle" font-family="sans-serif" font-size="12" font-weight="600" fill="#23221F">cmd/dfs-flow</text>
  <text x="378" y="56" text-anchor="middle" font-family="sans-serif" font-size="10" fill="#867E72">wb CLI (Envelope v1)</text>
  <rect x="108" y="92" width="244" height="44" rx="8" fill="#EBF3F2" stroke="#2F6F6D" stroke-width="1.6"/>
  <text x="230" y="112" text-anchor="middle" font-family="sans-serif" font-size="12.5" font-weight="700" fill="#2F6F6D">internal/app.Service</text>
  <text x="230" y="127" text-anchor="middle" font-family="sans-serif" font-size="10" fill="#57524A">stream · graph · terminal · agents · files</text>
  <rect x="24" y="156" width="90" height="28" rx="6" fill="#FFFDF9" stroke="#B7AEA0"/>
  <text x="69" y="174" text-anchor="middle" font-family="sans-serif" font-size="11" fill="#57524A">workflow</text>
  <rect x="130" y="156" width="90" height="28" rx="6" fill="#FFFDF9" stroke="#B7AEA0"/>
  <text x="175" y="174" text-anchor="middle" font-family="sans-serif" font-size="11" fill="#57524A">executor</text>
  <rect x="236" y="156" width="90" height="28" rx="6" fill="#FFFDF9" stroke="#B7AEA0"/>
  <text x="281" y="174" text-anchor="middle" font-family="sans-serif" font-size="11" fill="#57524A">verifier</text>
  <rect x="342" y="156" width="90" height="28" rx="6" fill="#FFFDF9" stroke="#B7AEA0"/>
  <text x="387" y="174" text-anchor="middle" font-family="sans-serif" font-size="11" fill="#57524A">workspace</text>
  <line x1="144" y1="43" x2="168" y2="43" stroke="#2F6F6D" stroke-width="1.6"/>
  <line x1="230" y1="66" x2="230" y2="92" stroke="#2F6F6D" stroke-width="1.6"/>
  <path d="M 378 66 L 378 79 L 260 79 L 260 92" fill="none" stroke="#2F6F6D" stroke-width="1.5"/>
  <line x1="150" y1="136" x2="69" y2="156" stroke="#9C9488" stroke-width="1.2"/>
  <line x1="205" y1="136" x2="175" y2="156" stroke="#9C9488" stroke-width="1.2"/>
  <line x1="255" y1="136" x2="281" y2="156" stroke="#9C9488" stroke-width="1.2"/>
  <line x1="310" y1="136" x2="387" y2="156" stroke="#9C9488" stroke-width="1.2"/>
</svg>`;

const ARCH_SVG_B64 = typeof btoa === "function" ? btoa(unescape(encodeURIComponent(ARCH_SVG))) : "";

export const DEMO_AGENTS: AgentEntry[] = [
  {
    profile: {
      id: "claude-cli",
      label: "Claude Code CLI",
      protocol: "cli",
      driver: "claude",
      command: "claude",
      roles: ["planner", "builder", "reviewer"]
    },
    builtin: true,
    available: true,
    resolved_path: "~/AppData/Roaming/npm/node_modules/@anthropic-ai/claude-code/bin/claude.exe"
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
  },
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
      id: "agy-acp",
      label: "Antigravity (ACP)",
      protocol: "acp",
      driver: "acp",
      command: "agy",
      args: ["acp"],
      roles: ["planner", "builder", "reviewer"]
    },
    builtin: true,
    available: true,
    resolved_path: "~/AppData/Local/agy/bin/agy.exe"
  }
];

export const DEMO_PROJECTS: ProjectGroup[] = [
  {
    repo: DEMO_REPO,
    repo_name: "dfs-flow",
    needs_attention: 1,
    running: 0,
    completed: 1,
    latest_activity: new Date().toISOString(),
    runs: [
      {
        run_dir: DEMO_RUN_DIR,
        repo: DEMO_REPO,
        repo_name: "dfs-flow",
        run_id: "demo-01",
        brief: "为 internal/app 增加路径越界与符号链接校验",
        stage: "review",
        gate: "review_delivery",
        roles: { planner: "claude-cli", builder: "codex-cli", reviewer: "claude-cli" },
        plan_revision: 2,
        attempt_count: 2,
        attempt_limit: 3,
        failed_attempts: 1,
        status_bucket: "needs_attention",
        lock: { held: false, status: "unlocked" },
        updated_at: new Date().toISOString(),
        source: "recent"
      },
      {
        run_dir: "demo://dfs-flow/wb-lock-probe",
        repo: DEMO_REPO,
        repo_name: "dfs-flow",
        run_id: "demo-02",
        brief: "workbench 锁探测超时安全回收",
        stage: "complete",
        roles: { planner: "claude-cli", builder: "codex-cli", reviewer: "claude-cli" },
        plan_revision: 1,
        attempt_count: 1,
        attempt_limit: 3,
        failed_attempts: 0,
        status_bucket: "completed",
        lock: { held: false, status: "unlocked" },
        updated_at: new Date(Date.now() - 2 * 3600 * 1000).toISOString(),
        source: "recent"
      }
    ]
  }
];

export const DEMO_VIEW: RunView = {
  run_dir: DEMO_RUN_DIR,
  run_file: `${DEMO_RUN_DIR}/run.json`,
  repo: DEMO_REPO,
  read_only: true,
  schema_version: 4,
  mode: "workbench",
  stage: "review",
  gate: "review_delivery",
  roles: { planner: "claude-cli", builder: "codex-cli", reviewer: "claude-cli" },
  run_id: "demo-01",
  spec_sha256: "8d3f2a9c1b4e7f6d5a8c9b0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a",
  base_sha: BASE_SHA,
  candidate: ROUND2_SHA,
  contract_frozen: true,
  task: {
    schema_version: 4,
    revision: "1",
    brief: "为 internal/app 增加路径越界与符号链接校验",
    acceptance: "拒绝 .. 穿越、绝对路径与父目录符号链接逃逸，全部测试通过",
    base_sha: BASE_SHA,
    scope: ["internal/app/logs.go", "internal/app/logs_test.go", "desktop/bridge/service.go"],
    verify: { kind: "go-test", package: "./internal/app", test: "TestReadPlanArtifact" },
    roles: { planner: "claude-cli", builder: "codex-cli", reviewer: "claude-cli" },
    max_attempts: 3
  },
  plan_revisions: [
    { revision: 1, planner_profile: "claude-cli", artifact: "plan/rev-1.md", feedback: "补上中间父目录符号链接校验" },
    { revision: 2, planner_profile: "claude-cli", artifact: "plan/rev-2.md", confirmed: true }
  ],
  attempts: [
    {
      attempt: 1,
      builder_profile: "codex-cli",
      candidate: ROUND1_SHA,
      key: { run_id: "demo-01", spec_sha256: "8d3f", attempt: 1, candidate: ROUND1_SHA },
      report: { key: { run_id: "demo-01", spec_sha256: "8d3f", attempt: 1, candidate: ROUND1_SHA }, outcome: "rejected", reason: "test_failed", evidence: "attempts/1/result.json" },
      failure_reason: "中间父目录符号链接逃逸未被叶子 os.Lstat 拦截"
    },
    {
      attempt: 2,
      builder_profile: "codex-cli",
      candidate: ROUND2_SHA,
      key: { run_id: "demo-01", spec_sha256: "8d3f", attempt: 2, candidate: ROUND2_SHA },
      report: { key: { run_id: "demo-01", spec_sha256: "8d3f", attempt: 2, candidate: ROUND2_SHA }, outcome: "accepted", reason: "all_passed", evidence: "attempts/2/result.json" },
      review: {
        attempt: 2,
        candidate: ROUND2_SHA,
        reviewer_profile: "claude-cli",
        verdict: "approve",
        summary: "逐级 os.Lstat + EvalSymlinks 边界清晰，改动严格限定在 scope 内，无阻断问题。"
      }
    }
  ],
  lock: { held: false, status: "unlocked" },
  actions: {
    can_edit_draft: false,
    can_run_plan: false,
    can_confirm_plan: false,
    can_return_plan: false,
    can_execute_step: false,
    can_confirm_delivery: true,
    can_return_candidate: true,
    can_unlock_stale: false
  },
  progress: { stage_index: 5, stage_total: 6, plan_revision: 2, attempt_count: 2, attempt_limit: 3 }
};

export const DEMO_PLAN_MD = `### 实现方案（第 2 版 · 已确认）

1. 在 \`internal/app/files.go\` 抽出 \`resolveContainedRegularFile(rootDir, relPath)\`。
2. 逐级对每个路径段执行 \`os.Lstat\`，拒绝任何符号链接目录或文件。
3. 最后通过 \`filepath.EvalSymlinks\` 复核真实路径仍落在根目录之内。
4. 补充父目录符号链接逃逸回归测试 \`TestReadPlanArtifactRejectsParentSymlink\`。`;

export const DEMO_GRAPH: GitGraphView = {
  run_dir: DEMO_RUN_DIR,
  repo: DEMO_REPO,
  head_sha: MAIN_TIP,
  branch: "feat/stage3-desktop-ui",
  base_sha: BASE_SHA,
  current_candidate: ROUND2_SHA,
  truncated: false,
  nodes: [
    {
      sha: ROUND2_SHA,
      short_sha: "9c4d7e20",
      parents: [ROUND1_SHA],
      refs: ["dfs/wb-demo-01"],
      author: "codex-cli",
      subject: "dfs: wb demo-01 attempt 2 (codex-cli) — 逐级 Lstat 拦截父目录逃逸",
      committed_at: new Date(Date.now() - 8 * 60000).toISOString(),
      is_current_candidate: true,
      attempt: 2,
      builder_profile: "codex-cli",
      verify_outcome: "accepted",
      review_verdict: "approve"
    },
    {
      sha: ROUND1_SHA,
      short_sha: "4a7c12d9",
      parents: [BASE_SHA],
      author: "codex-cli",
      subject: "dfs: wb demo-01 attempt 1 (codex-cli) — 初版叶子路径 Lstat 校验",
      committed_at: new Date(Date.now() - 18 * 60000).toISOString(),
      attempt: 1,
      builder_profile: "codex-cli",
      verify_outcome: "rejected"
    },
    {
      sha: MAIN_TIP,
      short_sha: "1b344180",
      parents: [BASE_SHA],
      refs: ["HEAD -> feat/stage3-desktop-ui"],
      author: "ROM4n2",
      subject: "feat(app,executor,workspace,bridge): add structured stream, git graph, terminal port",
      committed_at: new Date(Date.now() - 25 * 60000).toISOString()
    },
    {
      sha: BASE_SHA,
      short_sha: "e53de201",
      parents: [],
      refs: ["origin/feat"],
      author: "ROM4n2",
      subject: "feat(app,bridge,executor): add agent catalog, role dialogue, and file contracts",
      committed_at: new Date(Date.now() - 90 * 60000).toISOString(),
      is_base: true
    }
  ]
};

export const DEMO_DIFF: DiffView = {
  run_dir: DEMO_RUN_DIR,
  attempt: 2,
  against: "base",
  from_sha: BASE_SHA,
  to_sha: ROUND2_SHA,
  truncated: false,
  total_bytes: 1840,
  files: [
    { path: "internal/app/logs.go", status: "M", additions: 14, deletions: 3 },
    { path: "internal/app/logs_test.go", status: "M", additions: 42, deletions: 0 },
    { path: "desktop/bridge/service.go", status: "M", additions: 5, deletions: 1 }
  ],
  patch: `diff --git a/internal/app/logs.go b/internal/app/logs.go
--- a/internal/app/logs.go
+++ b/internal/app/logs.go
@@ -118,9 +118,16 @@ func (s *Service) ReadPlanArtifact(runDir string, rev int) (LogChunk, error) {
      if rev < 1 {
        return LogChunk{}, appErr("input", "方案版本号必须大于 0", "", "", false)
      }
-	path := filepath.Join(runDir, fmt.Sprintf("plan/rev-%d.md", rev))
-	data, err := os.ReadFile(path)
+	rel := fmt.Sprintf("plan/rev-%d.md", rev)
+	target, info, err := resolveContainedRegularFile(runDir, rel)
+	if err != nil {
+		return LogChunk{}, err
+	}
+	return readBoundedRegularFile(target, info, MaxLogChunkBytes)
 }
diff --git a/internal/app/logs_test.go b/internal/app/logs_test.go
--- a/internal/app/logs_test.go
+++ b/internal/app/logs_test.go
@@ -210,3 +210,12 @@ func TestReadPlanArtifactRejectsTraversalAndSymlink(t *testing.T) {
+	// 验证父目录符号链接逃逸会被逐级 os.Lstat 拒绝
+	if _, err := svc.ReadPlanArtifact(outDir, 1); err == nil {
+		t.Fatal("expected parent symlink escape rejected")
+	}
+}`
};

export const DEMO_ARTIFACTS: RunArtifactsResult = {
  run_dir: DEMO_RUN_DIR,
  repo: DEMO_REPO,
  summary: {
    stage: "review",
    gate: "review_delivery",
    brief: "为 internal/app 增加路径越界与符号链接校验",
    acceptance: "拒绝 .. 穿越、绝对路径与父目录符号链接逃逸，全部测试通过",
    plan_revision: 2,
    attempt_count: 2,
    candidate: ROUND2_SHA,
    latest_verify_passed: true,
    latest_review_verdict: "approve",
    latest_review_summary: "逐级 os.Lstat 边界清晰，严格限定在 scope 内。"
  },
  artifacts: [
    { scope: "run", path: "plan/rev-2.md", title: "实现方案第 2 版", category: "plan", kind: "markdown", size: 1240 },
    { scope: "repo", path: "docs/api.md", title: "工作台扩展接口契约", category: "doc", kind: "markdown", size: 2480 },
    { scope: "repo", path: "docs/architecture.svg", title: "单向依赖架构图", category: "image", kind: "image", size: 3200 },
    { scope: "run", path: "task.json", title: "任务清单 (task.json)", category: "contract", kind: "json", size: 860 }
  ]
};

export const DEMO_FILE_ENTRIES: WorkspaceFileEntry[] = [
  { path: "internal/app/logs.go", name: "logs.go", is_dir: false, size: 4820, ext: ".go", kind: "code" },
  { path: "docs/api.md", name: "api.md", is_dir: false, size: 2480, ext: ".md", kind: "markdown" },
  { path: "docs/architecture.svg", name: "architecture.svg", is_dir: false, size: 3200, ext: ".svg", kind: "image" }
];

export const DEMO_FILES: Record<string, FileContentView> = {
  "run:plan/rev-2.md": {
    scope: "run", path: "plan/rev-2.md", name: "rev-2.md", kind: "markdown", language: "markdown",
    content: DEMO_PLAN_MD, total_bytes: 1240, truncated: false, binary: false
  },
  "repo:docs/api.md": {
    scope: "repo", path: "docs/api.md", name: "api.md", kind: "markdown", language: "markdown",
    content: `## 工作台核心契约\n\n| 接口 | 作用 |\n| --- | --- |\n| \`ReadStreamEvents\` | 回放结构化执行事件流 |\n| \`ReadGitGraph\` | 只读 git log 拓扑 + 运行标记叠加 |\n| \`OpenWorktreeTerminal\` | 安全拉起系统终端进入隔离工作树 |\n| \`ListAgents\` | 探测内置与自定义 CLI/ACP Agent |`,
    total_bytes: 2480, truncated: false, binary: false
  },
  "repo:docs/architecture.svg": {
    scope: "repo", path: "docs/architecture.svg", name: "architecture.svg", kind: "image",
    mime_type: "image/svg+xml", data_base64: ARCH_SVG_B64, total_bytes: 3200, truncated: false, binary: true
  },
  "run:task.json": {
    scope: "run", path: "task.json", name: "task.json", kind: "json", language: "json",
    content: JSON.stringify(DEMO_VIEW.task, null, 2), total_bytes: 860, truncated: false, binary: false
  },
  "repo:internal/app/logs.go": {
    scope: "repo", path: "internal/app/logs.go", name: "logs.go", kind: "code", language: "go",
    content: `package app\n\n// ReadPlanArtifact 只读读取指定方案修订（plan/rev-<n>.md）。\nfunc (s *Service) ReadPlanArtifact(runDir string, rev int) (LogChunk, error) {\n\tif rev < 1 {\n\t\treturn LogChunk{}, appErr("input", "方案版本号必须大于 0", "", "", false)\n\t}\n\trel := fmt.Sprintf("plan/rev-%d.md", rev)\n\ttarget, info, err := resolveContainedRegularFile(runDir, rel)\n\tif err != nil {\n\t\treturn LogChunk{}, err\n\t}\n\treturn readBoundedRegularFile(target, info, MaxLogChunkBytes)\n}`,
    total_bytes: 4820, truncated: false, binary: false
  }
};

export const DEMO_STREAM: StreamEvent[] = [
  { seq: 1, kind: "thinking", role: "builder", profile_id: "codex-cli", title: "分析", summary: "检查 internal/app/logs.go 的符号链接校验边界", timestamp: new Date().toISOString() },
  { seq: 2, kind: "file_change", role: "builder", profile_id: "codex-cli", title: "文件变更", summary: "internal/app/logs.go, internal/app/logs_test.go", path: "internal/app/logs.go", status: "completed", timestamp: new Date().toISOString() },
  { seq: 3, kind: "command_output", role: "builder", profile_id: "codex-cli", title: "命令执行", summary: "go test -v ./internal/app -run TestReadPlanArtifact", detail: "=== PASS: TestReadPlanArtifactAllowsRelativeSubdir (0.01s)\n=== PASS: TestReadPlanArtifactRejectsTraversalAndSymlink (0.03s)\nPASS", status: "completed", timestamp: new Date().toISOString() },
  { seq: 4, kind: "text_delta", role: "reviewer", profile_id: "claude-cli", title: "审查结论", summary: "逐级 os.Lstat + EvalSymlinks 边界清晰，改动严格限定在 scope 内，建议交付。", timestamp: new Date().toISOString() }
];

export const DEMO_DIALOGUE: DialogueMessage[] = [
  { id: "d1", sender: "user", role: "planner", kind: "chat", content: "如果中间父目录是符号链接，只校验叶子节点够不够？", created_at: new Date().toISOString() },
  { id: "d2", sender: "agent", role: "planner", profile_id: "claude-cli", kind: "chat", content: "不够。仅对叶子路径调用 os.Lstat 无法拦截父目录符号链接逃逸，必须逐级 Lstat 并在末尾用 EvalSymlinks 核对。", created_at: new Date().toISOString() }
];

export const DEMO_LOG = `$ go test -v ./internal/app -run TestReadPlanArtifact
=== RUN   TestReadPlanArtifactAllowsRelativeSubdir
--- PASS: TestReadPlanArtifactAllowsRelativeSubdir (0.01s)
=== RUN   TestReadPlanArtifactRejectsTraversalAndSymlink
--- PASS: TestReadPlanArtifactRejectsTraversalAndSymlink (0.03s)
PASS
ok  \tgithub.com/ROM4n2/defensive-flow/internal/app\t0.412s`;
