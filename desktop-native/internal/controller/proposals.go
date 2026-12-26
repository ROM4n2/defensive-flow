package controller

import (
	"context"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

// LaunchBranchProposalRequest 描述从协调者消息内的支流提案拉起独立支流的请求。
type LaunchBranchProposalRequest struct {
	SessionID     string
	MessageID     string
	ProposalID    string
	WorkerProfile string
}

// DismissBranchProposalRequest 描述忽略协调者消息内某条拟派支流提案的请求。
type DismissBranchProposalRequest struct {
	SessionID  string
	MessageID  string
	ProposalID string
}

// LaunchBranchProposal 根据提案启动一条并行支流并回写状态；已启动提案幂等返回既有支流视图，
// 同一提案并发请求由单飞锁拒绝重复创建 Worktree。
func (c *WorkbenchController) LaunchBranchProposal(req LaunchBranchProposalRequest) (app.StartTributaryResult, error) {
	propKey := strings.TrimSpace(req.SessionID) + ":" + strings.TrimSpace(req.MessageID) + ":" + strings.TrimSpace(req.ProposalID)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return app.StartTributaryResult{}, toAppError("executor", context.Canceled)
	}
	if c.proposalInFlight[propKey] {
		c.mu.Unlock()
		ae := app.NormalizeAppError(&app.AppError{
			Code:      "run_locked",
			Message:   "该支流提案正在启动中，请勿重复操作",
			Retryable: true,
		})
		c.emitErr(ae)
		return app.StartTributaryResult{}, ae
	}
	c.proposalInFlight[propKey] = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.proposalInFlight, propKey)
		c.mu.Unlock()
	}()

	view, err := c.svc.InspectSession(req.SessionID)
	if err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return app.StartTributaryResult{}, ae
	}
	prop := findProposal(view.Messages, req.MessageID, req.ProposalID)
	if prop == nil {
		ae := app.NormalizeAppError(&app.AppError{Code: "input", Message: "未找到对应的并行支流提案"})
		c.emitErr(ae)
		return app.StartTributaryResult{}, ae
	}
	if prop.Status == app.ProposalStatusLaunched && prop.TributaryID != "" {
		tv, ierr := c.svc.InspectTributary(req.SessionID, prop.TributaryID)
		if ierr != nil {
			ae := toAppError("evidence", ierr)
			c.emitErr(ae)
			return app.StartTributaryResult{}, ae
		}
		return app.StartTributaryResult{View: tv, MainView: view}, nil
	}
	worker := strings.TrimSpace(req.WorkerProfile)
	if worker == "" {
		worker = prop.WorkerProfile
	}
	return c.startTributaryWithHook(app.StartTributaryRequest{
		SessionID:     req.SessionID,
		Title:         prop.Title,
		Brief:         prop.Brief,
		WorkerProfile: worker,
	}, func(tv app.TributaryView) bool {
		updated, uerr := c.svc.UpdateBranchProposalStatus(
			req.SessionID, req.MessageID, req.ProposalID,
			app.ProposalStatusLaunched, tv.Tributary.ID,
		)
		if uerr != nil {
			c.emitErr(toAppError("evidence", uerr))
			return false
		}
		c.emitSessionUpdated(updated)
		return true
	})
}

// DismissBranchProposal 将拟派支流提案标记为已忽略并刷新会话视图。
func (c *WorkbenchController) DismissBranchProposal(req DismissBranchProposalRequest) (app.SessionView, error) {
	updated, err := c.svc.UpdateBranchProposalStatus(
		req.SessionID, req.MessageID, req.ProposalID,
		app.ProposalStatusDismissed, "",
	)
	if err != nil {
		ae := toAppError("input", err)
		c.emitErr(ae)
		return app.SessionView{}, ae
	}
	c.emitSessionUpdated(updated)
	return updated, nil
}

func (c *WorkbenchController) autoDispatchProposals(sessionID, messageID string, proposals []app.BranchProposal) {
	if len(proposals) == 0 {
		return
	}
	settings, err := c.svc.GetSettings()
	if err != nil || settings.BranchDispatchMode != app.BranchDispatchAuto {
		return
	}
	for _, prop := range proposals {
		if prop.Status != "" && prop.Status != app.ProposalStatusProposed {
			continue
		}
		c.mu.Lock()
		if c.closed {
			c.mu.Unlock()
			return
		}
		c.wg.Add(1)
		c.mu.Unlock()
		p := prop
		go func() {
			defer c.wg.Done()
			_, _ = c.LaunchBranchProposal(LaunchBranchProposalRequest{
				SessionID:     sessionID,
				MessageID:     messageID,
				ProposalID:    p.ID,
				WorkerProfile: p.WorkerProfile,
			})
		}()
	}
}

func findProposal(messages []app.SessionMessage, messageID, proposalID string) *app.BranchProposal {
	for i := range messages {
		if messages[i].ID != messageID {
			continue
		}
		for j := range messages[i].BranchProposals {
			if messages[i].BranchProposals[j].ID == proposalID {
				p := messages[i].BranchProposals[j]
				return &p
			}
		}
		return nil
	}
	return nil
}
