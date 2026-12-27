package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func makeCLIRepo(t *testing.T) (repo, headSHA string) {
	t.Helper()
	repo = t.TempDir()
	git := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", "a.txt")
	git("commit", "-m", "init")
	return repo, git("rev-parse", "HEAD")
}

func TestConvergedWorkbenchCLISubcommandsAndEnvelope(t *testing.T) {
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(t.TempDir(), "cfg"))
	repo, headSHA := makeCLIRepo(t)
	svc := app.NewServiceWithDeps(app.Dependencies{SessionsDir: filepath.Join(t.TempDir(), "sessions")})

	// wb repo --json
	var out bytes.Buffer
	if err := executeWithService([]string{"wb", "repo", "--repo", repo, "--json"}, &out, svc); err != nil {
		t.Fatalf("wb repo failed: %v", err)
	}
	var repoEnv app.Envelope[app.RepoInfo]
	if err := json.Unmarshal(out.Bytes(), &repoEnv); err != nil || !repoEnv.OK || repoEnv.Data == nil || repoEnv.Data.HeadSHA != headSHA {
		t.Fatalf("unexpected wb repo envelope: %s err=%v", out.String(), err)
	}

	// wb agents --json
	out.Reset()
	if err := executeWithService([]string{"wb", "agents", "--json"}, &out, svc); err != nil {
		t.Fatalf("wb agents failed: %v", err)
	}
	var agentsEnv app.Envelope[[]app.AgentAvailability]
	if err := json.Unmarshal(out.Bytes(), &agentsEnv); err != nil || !agentsEnv.OK || agentsEnv.Data == nil || len(*agentsEnv.Data) == 0 {
		t.Fatalf("unexpected wb agents envelope: %s err=%v", out.String(), err)
	}
	for _, a := range *agentsEnv.Data {
		if a.Diagnostic == nil || a.Diagnostic.State == "" {
			t.Fatalf("expected diagnostic state in wb agents --json for %s: %+v", a.Profile.ID, a)
		}
	}

	// wb agents text output preserves columns and includes diagnostic state.
	out.Reset()
	if err := executeWithService([]string{"wb", "agents"}, &out, svc); err != nil {
		t.Fatalf("wb agents text failed: %v", err)
	}
	if lines := strings.Split(strings.TrimSpace(out.String()), "\n"); len(lines) == 0 || len(strings.Split(lines[0], "\t")) < 6 {
		t.Fatalf("expected 6+ tab columns in wb agents text output, got: %q", out.String())
	}

	// wb sessions --json (empty list)
	out.Reset()
	if err := executeWithService([]string{"wb", "sessions", "--json"}, &out, svc); err != nil {
		t.Fatalf("wb sessions failed: %v", err)
	}
	var sessEnv app.Envelope[app.ListSessionsResult]
	if err := json.Unmarshal(out.Bytes(), &sessEnv); err != nil || !sessEnv.OK || sessEnv.Data == nil {
		t.Fatalf("unexpected wb sessions envelope: %s err=%v", out.String(), err)
	}

	// wb diff --repo (working tree)
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := executeWithService([]string{"wb", "diff", "--repo", repo, "--json"}, &out, svc); err != nil {
		t.Fatalf("wb diff working tree failed: %v", err)
	}
	var wtEnv app.Envelope[app.WorkingTreeDiffResult]
	if err := json.Unmarshal(out.Bytes(), &wtEnv); err != nil || !wtEnv.OK || wtEnv.Data == nil || len(wtEnv.Data.Files) != 1 {
		t.Fatalf("unexpected wb diff working tree envelope: %s err=%v", out.String(), err)
	}

	// wb diff rejects half-specified --from without --to with silentExitError + JSON envelope.
	out.Reset()
	err := executeWithService([]string{"wb", "diff", "--repo", repo, "--from", headSHA, "--json"}, &out, svc)
	var silent silentExitError
	if !errors.As(err, &silent) {
		t.Fatalf("expected silentExitError for invalid --from/--to, got %v", err)
	}
	var errEnv app.Envelope[any]
	if uerr := json.Unmarshal(out.Bytes(), &errEnv); uerr != nil || errEnv.OK || errEnv.Error == nil {
		t.Fatalf("expected JSON error envelope, got %s err=%v", out.String(), uerr)
	}

	// Removed legacy subcommands must fail cleanly.
	out.Reset()
	if err := executeWithService([]string{"wb", "init", "--json"}, &out, svc); err == nil {
		t.Fatal("expected legacy 'wb init' rejected")
	}
}
