package controller

import (
	"context"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func (f *fakeBackend) SearchSessions(context.Context, app.SearchSessionsRequest) (app.SearchSessionsResult, error) {
	return app.SearchSessionsResult{}, nil
}

func (f *fakeBackend) ForkSession(context.Context, app.ForkSessionRequest) (app.ForkSessionResult, error) {
	return app.ForkSessionResult{}, nil
}

func (f *fakeBackend) ListRemoteACPSessions(context.Context, app.ListRemoteACPSessionsRequest) (app.ListRemoteACPSessionsResult, error) {
	return app.ListRemoteACPSessionsResult{}, nil
}

func (f *fakeBackend) ListExternalSessions(context.Context, app.ListExternalSessionsRequest) (app.ListExternalSessionsResult, error) {
	return app.ListExternalSessionsResult{}, nil
}

func (f *fakeBackend) AttachRemoteACPSession(context.Context, app.AttachRemoteACPSessionRequest) (app.SessionView, error) {
	return app.SessionView{}, nil
}

func (f *fakeBackend) ListBranches(context.Context, string) (app.ListBranchesResult, error) {
	return app.ListBranchesResult{}, nil
}

func (f *fakeBackend) SwitchBranch(context.Context, app.SwitchBranchRequest) (app.ListBranchesResult, error) {
	return app.ListBranchesResult{}, nil
}

func (f *fakeBackend) CreateBranch(context.Context, app.CreateBranchRequest) (app.ListBranchesResult, error) {
	return app.ListBranchesResult{}, nil
}

func (f *fakeBackend) ListStashes(context.Context, string) (app.ListStashesResult, error) {
	return app.ListStashesResult{}, nil
}

func (f *fakeBackend) PushStash(context.Context, app.PushStashRequest) (app.ListStashesResult, error) {
	return app.ListStashesResult{}, nil
}

func (f *fakeBackend) ApplyStash(context.Context, app.StashActionRequest) (app.ListStashesResult, error) {
	return app.ListStashesResult{}, nil
}

func (f *fakeBackend) PopStash(context.Context, app.StashActionRequest) (app.ListStashesResult, error) {
	return app.ListStashesResult{}, nil
}

func (f *fakeBackend) DropStash(context.Context, app.StashActionRequest) (app.ListStashesResult, error) {
	return app.ListStashesResult{}, nil
}

func (f *fakeBackend) ListRepoWorktrees(context.Context, string) (app.ListRepoWorktreesResult, error) {
	return app.ListRepoWorktreesResult{}, nil
}

func (f *fakeBackend) RemoveRepoWorktree(context.Context, app.RemoveRepoWorktreeRequest) (app.ListRepoWorktreesResult, error) {
	return app.ListRepoWorktreesResult{}, nil
}

func (f *fakeBackend) PruneRepoWorktrees(context.Context, string) (app.PruneRepoWorktreesResult, error) {
	return app.PruneRepoWorktreesResult{}, nil
}
