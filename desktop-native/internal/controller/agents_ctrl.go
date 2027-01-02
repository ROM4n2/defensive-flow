package controller

import (
	"strings"
	"unicode"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (c *WorkbenchController) emitAgentsCatalog(cat app.AgentsCatalogResult) {
	avail := make([]app.AgentAvailability, 0, len(cat.Agents))
	for _, entry := range cat.Agents {
		avail = append(avail, app.AgentAvailability{
			Profile:      entry.Profile,
			Available:    entry.Available,
			ResolvedPath: entry.ResolvedPath,
			Error:        entry.Error,
			Diagnostic:   entry.Diagnostic,
		})
	}
	c.post(func() {
		if c.cb.OnAgentsCatalog != nil {
			c.cb.OnAgentsCatalog(cat)
		}
		if c.cb.OnAgents != nil {
			c.cb.OnAgents(avail)
		}
	})
}

// ListAgents 读取全部内置/自定义 Agent（含诊断缓存）及默认角色绑定。
func (c *WorkbenchController) ListAgents() (app.AgentsCatalogResult, error) {
	res, err := c.svc.ListAgents(c.ctx)
	if err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return app.AgentsCatalogResult{}, ae
	}
	c.emitAgentsCatalog(res)
	return res, nil
}

// RefreshAgents 失效探测缓存并强制重新探测本机 Agent。
func (c *WorkbenchController) RefreshAgents() (app.AgentsCatalogResult, error) {
	res, err := c.svc.RefreshAgents(c.ctx)
	if err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return app.AgentsCatalogResult{}, ae
	}
	c.emitAgentsCatalog(res)
	return res, nil
}

// SaveCustomAgent 新增或更新自定义 Agent 配置。
func (c *WorkbenchController) SaveCustomAgent(prof app.AgentProfile) (app.AgentsCatalogResult, error) {
	res, err := c.svc.SaveCustomAgent(c.ctx, prof)
	if err != nil {
		ae := toAppError("input", err)
		c.emitErr(ae)
		return app.AgentsCatalogResult{}, ae
	}
	c.emitAgentsCatalog(res)
	c.emitNotice("已保存自定义 Agent：" + prof.ID)
	return res, nil
}

// DeleteCustomAgent 删除指定的自定义 Agent 配置。
func (c *WorkbenchController) DeleteCustomAgent(id string) (app.AgentsCatalogResult, error) {
	return c.DeleteCustomAgentWithFallback(id, "")
}

// DeleteCustomAgentWithFallback 删除自定义 Agent；如目标正被默认角色引用则先改绑至 fallbackID。
func (c *WorkbenchController) DeleteCustomAgentWithFallback(id, fallbackID string) (app.AgentsCatalogResult, error) {
	var (
		res app.AgentsCatalogResult
		err error
	)
	if strings.TrimSpace(fallbackID) == "" {
		res, err = c.svc.DeleteCustomAgent(c.ctx, id)
	} else {
		res, err = c.svc.DeleteCustomAgentWithFallback(c.ctx, id, fallbackID)
	}
	if err != nil {
		ae := toAppError("input", err)
		c.emitErr(ae)
		return app.AgentsCatalogResult{}, ae
	}
	c.emitAgentsCatalog(res)
	c.emitNotice("已删除自定义 Agent：" + strings.TrimSpace(id))
	return res, nil
}

// TestAgentConnection 仅在用户主动点击时对单条 Agent 执行有界只读连接检查。
func (c *WorkbenchController) TestAgentConnection(profileID string) (app.AgentEntry, error) {
	entry, err := c.svc.TestAgentConnection(c.ctx, profileID)
	if err != nil {
		ae := toAppError("input", err)
		c.emitErr(ae)
		return app.AgentEntry{}, ae
	}
	if entry.Diagnostic != nil {
		switch entry.Diagnostic.State {
		case app.ReadinessProbedReady:
			msg := "连接检查通过：" + entry.Profile.ID
			if entry.Diagnostic.Version != "" {
				msg += "（" + entry.Diagnostic.Version + "）"
			}
			c.emitNotice(msg)
		case app.ReadinessNotInstalled:
			c.emitNotice("未检测到可执行文件：" + entry.Profile.ID)
		default:
			if entry.Diagnostic.ActionableReason != "" {
				c.emitNotice("检查提示：" + entry.Diagnostic.ActionableReason)
			}
		}
	}
	return entry, nil
}

// UpdateDefaultRoles 校验并保存默认角色绑定。
func (c *WorkbenchController) UpdateDefaultRoles(roles workflow.RoleBindings) (app.AgentsCatalogResult, error) {
	res, err := c.svc.UpdateDefaultRoles(c.ctx, roles)
	if err != nil {
		ae := toAppError("input", err)
		c.emitErr(ae)
		return app.AgentsCatalogResult{}, ae
	}
	c.emitAgentsCatalog(res)
	c.emitNotice("已保存默认角色绑定")
	return res, nil
}

// TokenizeArgs 按引号（单/双引号）与空白切分自定义 Agent 启动参数，保持与 Wails 前端一致。
func TokenizeArgs(raw string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	active := false
	for _, ch := range raw {
		if quote != 0 {
			if ch == quote {
				quote = 0
			} else {
				cur.WriteRune(ch)
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			active = true
			continue
		}
		if unicode.IsSpace(ch) {
			if active {
				out = append(out, cur.String())
				cur.Reset()
				active = false
			}
			continue
		}
		cur.WriteRune(ch)
		active = true
	}
	if active {
		out = append(out, cur.String())
	}
	return out
}
