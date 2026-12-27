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
	res, err := c.svc.DeleteCustomAgent(c.ctx, id)
	if err != nil {
		ae := toAppError("input", err)
		c.emitErr(ae)
		return app.AgentsCatalogResult{}, ae
	}
	c.emitAgentsCatalog(res)
	c.emitNotice("已删除自定义 Agent：" + strings.TrimSpace(id))
	return res, nil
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
