package trial

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"path/filepath"
	"time"
)

type snapshot struct {
	workflow.Run
	Hashes     []string  `json:"result_sha256"`
	FeedbackAt time.Time `json:"feedback_at,omitzero"`
}

func FailureSummary(root string, p workflow.Report) (string, error) {
	return failureSummary(root, p)
}

func failureSummary(root string, p workflow.Report) (string, error) {
	data, e := regular(root, p.Evidence)
	if e != nil {
		return "", e
	}
	var r result
	if e = decode(data, &r); e != nil {
		return "", e
	}
	// 不转发测试原文，仅给出可定位的用例名和相对证据位置。
	msg := "test_failed: "
	for _, name := range r.Assessment.Failures {
		if len(msg)+len(name) > 800 {
			break
		}
		if pkgPattern.MatchString(name) {
			msg += name + " "
		}
	}
	return msg + "(" + p.Evidence + ")", nil
}

func Load(path string) (workflow.Run, error) {
	var empty workflow.Run
	if filepath.Base(path) != "run.json" {
		return empty, fmt.Errorf("expected final run.json")
	}
	root := filepath.Dir(path)
	data, e := regular(root, "run.json")
	if e != nil {
		return empty, e
	}
	var s snapshot
	if e = decode(data, &s); e != nil {
		return empty, e
	}
	task, e := regular(root, "task.json")
	if e != nil {
		return empty, e
	}
	q, e := parseTask(task, s.SpecSHA256)
	if e != nil {
		return empty, e
	}
	r, e := start(q, s.RunID, s.SpecSHA256)
	if e != nil {
		return empty, e
	}
	i := 0
	for _, a := range s.Attempts {
		k, e := r.BeginAttempt(a.Key.Candidate, a.Source)
		if e != nil || a.Key != k {
			return empty, fmt.Errorf("invalid attempt")
		}
		if a.Report == nil {
			if s.StopReason == "" {
				return empty, fmt.Errorf("unfinished verification")
			}
			continue
		}
		p, hash, e := readResult(root, k, q.Package, q.Test)
		if e != nil {
			return empty, e
		}
		if p != *a.Report || i >= len(s.Hashes) || s.Hashes[i] != hash {
			return empty, fmt.Errorf("report mismatch")
		}
		if e = r.ApplyReport(p); e != nil {
			return empty, e
		}
		i++
	}
	if s.StopReason != "" && r.StopReason == "" {
		if e = r.Stop(s.StopReason); e != nil {
			return empty, e
		}
	}
	rebuilt, e := json.MarshalIndent(snapshot{r, s.Hashes, s.FeedbackAt}, "", "  ")
	if e != nil || i != len(s.Hashes) || !bytes.Equal(data, rebuilt) || (r.Stage != workflow.Complete && r.StopReason == "") {
		return empty, fmt.Errorf("inconsistent snapshot")
	}
	return s.Run, nil
}
