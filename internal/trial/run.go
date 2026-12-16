package trial

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"io"
	"os"
	"path/filepath"
	"time"
)

type Options struct{ Repo, Spec, Confirm, Out string }
type Builder interface {
	Source() string
	Edit(context.Context, string, workflow.Task, string) error
}

type diagnosticBuilder interface {
	setDiagnostic(io.Writer)
	version() string
}

func start(q workflow.Task, id, digest string) (workflow.Run, error) {
	r, e := workflow.NewTrial(q, id, digest)
	if e != nil {
		return r, e
	}
	if e = r.Confirm(); e != nil {
		return r, e
	}
	e = r.RecordPlan(q.ADR, q.Plan)
	return r, e
}

func Run(ctx context.Context, o Options, b Builder) (workflow.Run, error) {
	var empty workflow.Run
	data, e := os.ReadFile(o.Spec)
	if e != nil {
		return empty, e
	}
	q, e := parseTask(data, o.Confirm)
	if e != nil {
		return empty, e
	}
	id := rand.Text()
	r, e := start(q, id, o.Confirm)
	if e != nil {
		return empty, e
	}
	w, e := Prepare(ctx, o.Repo, o.Out, id, q)
	if e != nil {
		return empty, e
	}
	if e = save(filepath.Join(w.Out, "task.json"), data); e != nil {
		return empty, e
	}
	if e = saveJSON(filepath.Join(w.Out, "workspace.local.json"), w); e != nil {
		return empty, e
	}
	s := snapshot{Run: r}
	finish := func(reason string, cause error) (workflow.Run, error) {
		if reason != "" {
			if err := s.Stop(reason); err != nil {
				return empty, errors.Join(err, cause)
			}
		}
		file := filepath.Join(w.Out, "run.json")
		if err := saveJSON(file, s); err != nil {
			return empty, errors.Join(cause, err)
		}
		loaded, err := Load(file)
		if err != nil {
			return empty, errors.Join(err, cause)
		}
		return loaded, cause
	}
	feedback := ""
	for {
		source := "seed"
		if q.SeedSHA == "" || len(s.Attempts) > 0 {
			if b == nil {
				return finish("executor", fmt.Errorf("missing builder"))
			}
			source = b.Source()
			if source != "claude" && source != "codex" {
				return finish("executor", fmt.Errorf("unknown builder"))
			}
			if e = w.checkSource(ctx); e != nil {
				return finish("git", e)
			}
			if e = w.check(ctx, w.Builder, w.parent, "refs/heads/codex/trial-"+id, true); e != nil {
				return finish("git", e)
			}
			if feedback != "" {
				s.FeedbackAt = time.Now().UTC()
			}
			var log *os.File
			c, logged := b.(diagnosticBuilder)
			if logged {
				log, e = create(filepath.Join(w.Out, fmt.Sprintf("%s-%d.local.log", source, len(s.Attempts)+1)))
				if e != nil {
					return finish("evidence", e)
				}
				c.setDiagnostic(log)
			}
			e = b.Edit(ctx, w.Builder, q, feedback)
			if log != nil {
				c.setDiagnostic(nil)
				if err := errors.Join(log.Sync(), log.Close()); err != nil {
					return finish("evidence", errors.Join(err, e))
				}
			}
			if logged && c.version() != "" {
				if err := saveJSON(filepath.Join(w.Out, fmt.Sprintf("%s-%d.json", source, len(s.Attempts)+1)), c.version()); err != nil {
					return finish("evidence", errors.Join(err, e))
				}
			}
			if e != nil {
				return finish("executor", e)
			}
			status, err := git(ctx, w.Builder, "status", "--porcelain=v1", "-z", "--ignored", "--untracked-files=all")
			if err != nil {
				return finish("git", err)
			}
			if status == "" {
				return finish("executor", fmt.Errorf("builder returned no edit"))
			}
			if _, e = w.Commit(ctx, w.parent); e != nil {
				return finish("git", e)
			}
		}
		k, e := s.BeginAttempt(w.parent, source)
		if e != nil {
			return finish("git", e)
		}
		if e = saveJSON(filepath.Join(w.Out, fmt.Sprintf("pending-%d.json", k.Attempt)), s); e != nil {
			return finish("evidence", e)
		}
		report, e := w.Verify(ctx, k)
		if e != nil {
			return finish("evidence", e)
		}
		checked, hash, e := readResult(w.Out, k, q.Package, q.Test)
		if e != nil || report != checked {
			return finish("evidence", errors.Join(e, fmt.Errorf("report changed")))
		}
		next := s
		if e = next.ApplyReport(checked); e != nil {
			return finish("evidence", e)
		}
		next.Hashes = append(next.Hashes, hash)
		if e = saveJSON(filepath.Join(w.Out, fmt.Sprintf("verified-%d.json", k.Attempt)), next); e != nil {
			return finish("evidence", e)
		}
		s = next
		if s.StopReason != "" {
			return finish("", fmt.Errorf("trial stopped: %s", s.StopReason))
		}
		if s.Stage == workflow.Complete {
			return finish("", nil)
		}
		feedback, e = failureSummary(w.Out, checked)
		if e != nil {
			return finish("evidence", e)
		}
	}
}
