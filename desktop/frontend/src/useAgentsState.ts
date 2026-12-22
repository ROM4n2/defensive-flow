import { useCallback, useState } from "react";
import { workbenchApi } from "./api";
import type { AgentEntry, AgentProfile, AppError, RoleBindings } from "./types";

export function useAgentsState(
  onError: (err: AppError | null) => void,
  onToast: (msg: string) => void
) {
  const [agents, setAgents] = useState<AgentEntry[]>([]);
  const [defaultRoles, setDefaultRoles] = useState<RoleBindings>({
    planner: "claude-cli",
    builder: "codex-cli",
    reviewer: "claude-cli"
  });
  const [agentConfigPath, setAgentConfigPath] = useState<string>("");
  const [agentsBusy, setAgentsBusy] = useState(false);

  const refreshAgents = useCallback(async () => {
    setAgentsBusy(true);
    try {
      const res = await workbenchApi.listAgents();
      if (res.error) {
        onError(res.error);
        return;
      }
      if (res.result) {
        setAgents(res.result.agents ?? []);
        setDefaultRoles(res.result.default_roles);
        setAgentConfigPath(res.result.config_path ?? "");
      }
    } finally {
      setAgentsBusy(false);
    }
  }, [onError]);

  const handleSaveDefaultRoles = useCallback(
    async (roles: RoleBindings) => {
      setAgentsBusy(true);
      try {
        const res = await workbenchApi.updateDefaultRoles(roles);
        if (res.error) {
          onError(res.error);
          return;
        }
        if (res.result) {
          setAgents(res.result.agents ?? []);
          setDefaultRoles(res.result.default_roles);
          onToast("已保存默认角色绑定");
        }
      } finally {
        setAgentsBusy(false);
      }
    },
    [onError, onToast]
  );

  const handleSaveCustomAgent = useCallback(
    async (profile: AgentProfile): Promise<boolean> => {
      setAgentsBusy(true);
      try {
        const res = await workbenchApi.saveCustomAgent(profile);
        if (res.error) {
          onError(res.error);
          return false;
        }
        if (res.result) {
          setAgents(res.result.agents ?? []);
          onToast(`已保存 Agent：${profile.id}`);
        }
        return true;
      } finally {
        setAgentsBusy(false);
      }
    },
    [onError, onToast]
  );

  const handleDeleteCustomAgent = useCallback(
    async (id: string) => {
      setAgentsBusy(true);
      try {
        const res = await workbenchApi.deleteCustomAgent(id);
        if (res.error) {
          onError(res.error);
          return;
        }
        if (res.result) {
          setAgents(res.result.agents ?? []);
          onToast(`已删除 Agent：${id}`);
        }
      } finally {
        setAgentsBusy(false);
      }
    },
    [onError, onToast]
  );

  return {
    agents,
    setAgents,
    defaultRoles,
    agentConfigPath,
    agentsBusy,
    refreshAgents,
    handleSaveDefaultRoles,
    handleSaveCustomAgent,
    handleDeleteCustomAgent
  };
}
