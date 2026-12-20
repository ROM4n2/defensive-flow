import React, { useEffect, useState } from "react";
import { ArrowLeft, Cpu, PanelLeftOpen, Plus, RefreshCw, Trash2 } from "lucide-react";
import type { AgentEntry, AgentProfile, Protocol, Role, RoleBindings } from "../types";

interface AgentsViewProps {
  agents: AgentEntry[];
  defaultRoles: RoleBindings;
  configPath?: string;
  leftCollapsed: boolean;
  busy: boolean;
  onExpandLeft: () => void;
  onBackToRun: () => void;
  onRefresh: () => void;
  onSaveRoles: (roles: RoleBindings) => Promise<void>;
  onSaveCustomAgent: (profile: AgentProfile) => Promise<boolean>;
  onDeleteCustomAgent: (id: string) => Promise<void>;
}

const ALL_ROLES: { id: Role; label: string }[] = [
  { id: "planner", label: "架构规划" },
  { id: "builder", label: "代码实现" },
  { id: "reviewer", label: "代码审查" }
];

function tokenizeArgs(raw: string): string[] {
  const out: string[] = [];
  let cur = "";
  let quote: '"' | "'" | null = null;
  let active = false;
  for (let i = 0; i < raw.length; i++) {
    const ch = raw[i];
    if (quote) {
      if (ch === quote) quote = null;
      else cur += ch;
      continue;
    }
    if (ch === '"' || ch === "'") {
      quote = ch;
      active = true;
      continue;
    }
    if (/\s/.test(ch)) {
      if (active) {
        out.push(cur);
        cur = "";
        active = false;
      }
      continue;
    }
    cur += ch;
    active = true;
  }
  if (active) out.push(cur);
  return out;
}

export const AgentsView: React.FC<AgentsViewProps> = ({
  agents,
  defaultRoles,
  configPath,
  leftCollapsed,
  busy,
  onExpandLeft,
  onBackToRun,
  onRefresh,
  onSaveRoles,
  onSaveCustomAgent,
  onDeleteCustomAgent
}) => {
  const [planner, setPlanner] = useState(defaultRoles.planner);
  const [builder, setBuilder] = useState(defaultRoles.builder);
  const [reviewer, setReviewer] = useState(defaultRoles.reviewer ?? "");

  const [id, setId] = useState("");
  const [label, setLabel] = useState("");
  const [protocol, setProtocol] = useState<Protocol>("acp");
  const [driver, setDriver] = useState("acp");
  const [command, setCommand] = useState("");
  const [argsText, setArgsText] = useState("");
  const [roles, setRoles] = useState<Role[]>(["planner", "builder", "reviewer"]);

  useEffect(() => {
    setPlanner(defaultRoles.planner);
    setBuilder(defaultRoles.builder);
    setReviewer(defaultRoles.reviewer ?? "");
  }, [defaultRoles]);

  const toggleRole = (role: Role) => {
    setRoles((prev) =>
      prev.includes(role) ? prev.filter((r) => r !== role) : [...prev, role]
    );
  };

  const handleAdd = async (e: React.FormEvent) => {
    e.preventDefault();
    const ok = await onSaveCustomAgent({
      id: id.trim(),
      label: label.trim() || id.trim(),
      protocol,
      driver,
      command: command.trim(),
      args: tokenizeArgs(argsText),
      roles: roles.length > 0 ? roles : ["planner", "builder", "reviewer"]
    });
    if (ok) {
      setId("");
      setLabel("");
      setCommand("");
      setArgsText("");
    }
  };

  const plannerOptions = agents.filter((a) => a.profile.roles.includes("planner"));
  const builderOptions = agents.filter((a) => a.profile.roles.includes("builder"));
  const reviewerOptions = agents.filter((a) => a.profile.roles.includes("reviewer"));

  return (
    <main className="col col-center">
      <div className="pane-head">
        <div className="head-left">
          {leftCollapsed && (
            <button className="icon-btn" type="button" onClick={onExpandLeft} title="展开左侧栏">
              <PanelLeftOpen size={15} />
            </button>
          )}
          <div className="crumb">
            <span className="crumb-title">Agents 管理</span>
          </div>
        </div>
        <div className="head-tools">
          <button className="btn sm" type="button" onClick={onRefresh} disabled={busy}>
            <RefreshCw size={13} className={busy ? "spin" : ""} />
            <span>重新探测</span>
          </button>
          <button className="btn sm" type="button" onClick={onBackToRun}>
            <ArrowLeft size={13} />
            <span>返回运行</span>
          </button>
        </div>
      </div>

      <div className="agents-page">
        <div className="agents-intro">
          <h2>本地 Agent 与默认角色绑定</h2>
          <p>
            内置条目受保护，自定义 CLI / ACP Agent 会持久化保存到{" "}
            <code className="mono">{configPath || "agents.json"}</code>。
          </p>
        </div>

        <section className="panel-card">
          <h3>默认角色绑定（新建任务时自动带出）</h3>
          <div className="form-grid-3">
            <div className="field">
              <label>架构规划（Planner）</label>
              <select value={planner} onChange={(e) => setPlanner(e.target.value)}>
                {plannerOptions.map((a) => (
                  <option key={a.profile.id} value={a.profile.id}>
                    {a.profile.label} ({a.profile.id}){a.available ? "" : " · 不可用"}
                  </option>
                ))}
              </select>
            </div>
            <div className="field">
              <label>代码实现（Builder）</label>
              <select value={builder} onChange={(e) => setBuilder(e.target.value)}>
                {builderOptions.map((a) => (
                  <option key={a.profile.id} value={a.profile.id}>
                    {a.profile.label} ({a.profile.id}){a.available ? "" : " · 不可用"}
                  </option>
                ))}
              </select>
            </div>
            <div className="field">
              <label>代码审查（Reviewer）</label>
              <select value={reviewer} onChange={(e) => setReviewer(e.target.value)}>
                <option value="">默认跳过审查</option>
                {reviewerOptions.map((a) => (
                  <option key={a.profile.id} value={a.profile.id}>
                    {a.profile.label} ({a.profile.id}){a.available ? "" : " · 不可用"}
                  </option>
                ))}
              </select>
            </div>
          </div>
          <div className="panel-card-foot">
            <button
              className="btn jade sm"
              type="button"
              disabled={busy}
              onClick={() => onSaveRoles({ planner, builder, reviewer: reviewer || undefined })}
            >
              保存默认绑定
            </button>
          </div>
        </section>

        <section className="panel-card">
          <h3>已注册 Agent（{agents.length}）</h3>
          <div className="agent-table">
            {agents.map((item) => (
              <div className="agent-row" key={item.profile.id}>
                <div className="agent-left">
                  <span className="agent-icon">
                    <Cpu size={14} />
                  </span>
                  <div className="min-w-0">
                    <div className="agent-title">
                      <span>{item.profile.label}</span>
                      <span className="pill">{item.profile.protocol.toUpperCase()}</span>
                      <span className={`pill${item.builtin ? "" : " jade"}`}>
                        {item.builtin ? "内置" : "自定义"}
                      </span>
                      <span className={`pill${item.available ? " jade" : " amber"}`}>
                        {item.available ? "可用" : "未就绪"}
                      </span>
                    </div>
                    <div className="agent-sub mono">
                      {item.profile.id} · {item.profile.command}
                      {item.profile.args?.length ? ` ${item.profile.args.join(" ")}` : ""}
                      {item.resolved_path ? ` · ${item.resolved_path}` : ""}
                      {!item.available && item.error ? ` · ${item.error}` : ""}
                    </div>
                  </div>
                </div>
                {item.builtin ? (
                  <span className="muted-sm">只读</span>
                ) : (
                  <button
                    className="btn sm"
                    type="button"
                    disabled={busy}
                    onClick={() => onDeleteCustomAgent(item.profile.id)}
                  >
                    <Trash2 size={12} />
                    <span>删除</span>
                  </button>
                )}
              </div>
            ))}
          </div>
        </section>

        <form className="panel-card" onSubmit={handleAdd}>
          <h3>添加自定义 Agent</h3>
          <div className="form-grid-3">
            <div className="field">
              <label>ID（小写字母/数字/-/_）</label>
              <input
                value={id}
                onChange={(e) => setId(e.target.value)}
                placeholder="例如 my-acp"
                required
              />
            </div>
            <div className="field">
              <label>显示名称</label>
              <input
                value={label}
                onChange={(e) => setLabel(e.target.value)}
                placeholder="例如 My Local Agent"
              />
            </div>
            <div className="field">
              <label>协议</label>
              <select
                value={protocol}
                onChange={(e) => {
                  const p = e.target.value as Protocol;
                  setProtocol(p);
                  setDriver(p === "acp" ? "acp" : "cli-template");
                }}
              >
                <option value="acp">acp</option>
                <option value="cli">cli</option>
              </select>
            </div>
            <div className="field">
              <label>驱动</label>
              <select value={driver} onChange={(e) => setDriver(e.target.value)}>
                <option value="acp">acp</option>
                <option value="cli-template">cli-template</option>
                <option value="codex">codex</option>
                <option value="claude">claude</option>
              </select>
            </div>
            <div className="field">
              <label>命令名或可执行路径</label>
              <input
                value={command}
                onChange={(e) => setCommand(e.target.value)}
                placeholder="例如 codebuddy"
                required
              />
            </div>
            <div className="field">
              <label>启动参数（可选）</label>
              <input
                value={argsText}
                onChange={(e) => setArgsText(e.target.value)}
                placeholder="例如 acp --pure"
              />
            </div>
          </div>
          <div className="panel-card-foot split">
            <div className="role-checks">
              {ALL_ROLES.map((r) => (
                <label key={r.id} className="inline-check">
                  <input
                    type="checkbox"
                    checked={roles.includes(r.id)}
                    onChange={() => toggleRole(r.id)}
                  />
                  <span>{r.label}</span>
                </label>
              ))}
            </div>
            <button className="btn primary sm" type="submit" disabled={busy}>
              <Plus size={13} />
              <span>添加并保存</span>
            </button>
          </div>
        </form>
      </div>
    </main>
  );
};
