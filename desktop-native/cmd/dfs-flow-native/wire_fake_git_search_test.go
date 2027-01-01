package main

import (
	"context"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func (f *wireFakeBackend) SearchSessions(context.Context, app.SearchSessionsRequest) (app.SearchSessionsResult, error) {
	return app.SearchSessionsResult{}, nil
}

func (f *wireFakeBackend) ForkSession(context.Context, app.ForkSessionRequest) (app.ForkSessionResult, error) {
	return app.ForkSessionResult{}, nil
}

func (f *wireFakeBackend) ListRemoteACPSessions(context.Context, app.ListRemoteACPSessionsRequest) (app.ListRemoteACPSessionsResult, error) {
	return app.ListRemoteACPSessionsResult{}, nil
}

func (f *wireFakeBackend) ListExternalSessions(context.Context, app.ListExternalSessionsRequest) (app.ListExternalSessionsResult, error) {
	return app.ListExternalSessionsResult{}, nil
}

func (f *wireFakeBackend) AttachRemoteACPSession(context.Context, app.AttachRemoteACPSessionRequest) (app.SessionView, error) {
	return app.SessionView{}, nil
}

func (f *wireFakeBackend) ListBranches(context.Context, string) (app.ListBranchesResult, error) {
	return app.ListBranchesResult{}, nil
}

func (f *wireFakeBackend) SwitchBranch(context.Context, app.SwitchBranchRequest) (app.ListBranchesResult, error) {
	return app.ListBranchesResult{}, nil
}

func (f *wireFakeBackend) CreateBranch(context.Context, app.CreateBranchRequest) (app.ListBranchesResult, error) {
	return app.ListBranchesResult{}, nil
}

func (f *wireFakeBackend) ListStashes(context.Context, string) (app.ListStashesResult, error) {
	return app.ListStashesResult{}, nil
}

func (f *wireFakeBackend) PushStash(context.Context, app.PushStashRequest) (app.ListStashesResult, error) {
	return app.ListStashesResult{}, nil
}

func (f *wireFakeBackend) ApplyStash(context.Context, app.StashActionRequest) (app.ListStashesResult, error) {
	return app.ListStashesResult{}, nil
}

func (f *wireFakeBackend) PopStash(context.Context, app.StashActionRequest) (app.ListStashesResult, error) {
	return app.ListStashesResult{}, nil
}

func (f *wireFakeBackend) DropStash(context.Context, app.StashActionRequest) (app.ListStashesResult, error) {
	return app.ListStashesResult{}, nil
}

func (f *wireFakeBackend) ListRepoWorktrees(context.Context, string) (app.ListRepoWorktreesResult, error) {
	return app.ListRepoWorktreesResult{}, nil
}

func (f *wireFakeBackend) RemoveRepoWorktree(context.Context, app.RemoveRepoWorktreeRequest) (app.ListRepoWorktreesResult, error) {
	return app.ListRepoWorktreesResult{}, nil
}

func (f *wireFakeBackend) PruneRepoWorktrees(context.Context, string) (app.PruneRepoWorktreesResult, error) {
	return app.PruneRepoWorktreesResult{}, nil
}
