package trial

import (
	"bytes"
	"encoding/json"
)

type assessment struct {
	Outcome  string   `json:"outcome"`
	Reason   string   `json:"reason"`
	Target   string   `json:"target"`
	Failures []string `json:"failures"`
}
type pkgState struct {
	done   string
	tests  map[string]string
	failed bool
}

// 按包独立配对开始和终止事件，缺失用例或半截流不能据此派发修复。
func classify(data []byte, pkg, test string, code int) assessment {
	bad := assessment{Outcome: "blocked", Reason: "incomplete"}
	packages := map[string]*pkgState{}
	var failures []string
	if !bytes.HasSuffix(data, []byte("\n")) {
		return bad
	}
	for line := range bytes.Lines(data) {
		var ev struct{ Action, Package, Test, FailedBuild string }
		if json.Unmarshal(line, &ev) != nil {
			return bad
		}
		if ev.Action == "build-fail" || ev.FailedBuild != "" {
			bad.Reason = "build_error"
			return bad
		}
		if ev.Action == "build-output" {
			continue
		}
		if ev.Package == "" {
			return bad
		}
		p := packages[ev.Package]
		if ev.Action == "start" {
			if p != nil || ev.Test != "" {
				return bad
			}
			packages[ev.Package] = &pkgState{tests: map[string]string{}}
			continue
		}
		if p == nil || p.done != "" {
			return bad
		}
		switch ev.Action {
		case "output", "pause", "cont", "bench", "attr":
			continue
		case "run":
			if ev.Test == "" || p.tests[ev.Test] != "" {
				return bad
			}
			p.tests[ev.Test] = "run"
		case "pass", "skip", "fail":
			if ev.Test == "" {
				p.done = ev.Action
				continue
			}
			if p.tests[ev.Test] != "run" {
				return bad
			}
			p.tests[ev.Test] = ev.Action
			if ev.Action == "fail" {
				p.failed = true
				failures = append(failures, ev.Package+"."+ev.Test)
			}
		default:
			return bad
		}
	}
	for _, p := range packages {
		if p.done == "" || p.failed != (p.done == "fail") {
			return bad
		}
		for _, state := range p.tests {
			if state == "run" {
				return bad
			}
		}
	}
	target := packages[pkg]
	if target == nil {
		return bad
	}
	status := target.tests[test]
	if status != "pass" && status != "fail" {
		return bad
	}
	if code == 0 && status == "pass" && target.done == "pass" && len(failures) == 0 {
		return assessment{Outcome: "accepted", Target: status}
	}
	if code == 1 && len(failures) > 0 && target.done != "skip" {
		return assessment{Outcome: "rejected", Reason: "test_failed", Target: status, Failures: failures}
	}
	return bad
}
