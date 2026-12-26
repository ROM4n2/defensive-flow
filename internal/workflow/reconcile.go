package workflow

import (
	"maps"
	"slices"
)

// ReconcileOutcome 描述一次权威状态增量事件调和后的确定性结论。
type ReconcileOutcome struct {
	Action              DeltaAction
	NeedsResync         bool
	StaleAttemptDropped bool
	InvalidatedActions  int
	Snapshot            SessionSnapshot
}

func cloneLifecycle(ev *LifecycleEvent) *LifecycleEvent {
	if ev == nil {
		return nil
	}
	cp := *ev
	if ev.ElapsedMs != nil {
		v := *ev.ElapsedMs
		cp.ElapsedMs = &v
	}
	if ev.Usage != nil {
		u := *ev.Usage
		if ev.Usage.InputTokens != nil {
			v := *ev.Usage.InputTokens
			u.InputTokens = &v
		}
		if ev.Usage.OutputTokens != nil {
			v := *ev.Usage.OutputTokens
			u.OutputTokens = &v
		}
		if ev.Usage.TotalTokens != nil {
			v := *ev.Usage.TotalTokens
			u.TotalTokens = &v
		}
		if ev.Usage.CostUSD != nil {
			v := *ev.Usage.CostUSD
			u.CostUSD = &v
		}
		cp.Usage = &u
	}
	return &cp
}

func cloneTributary(t TributarySnapshot) TributarySnapshot {
	cp := t
	if t.Recovery != nil {
		r := *t.Recovery
		r.DirtyPaths = slices.Clone(t.Recovery.DirtyPaths)
		cp.Recovery = &r
	}
	if t.Acceptance != nil {
		a := *t.Acceptance
		cp.Acceptance = &a
	}
	cp.LastLifecycle = cloneLifecycle(t.LastLifecycle)
	if t.ExternalRefs != nil {
		cp.ExternalRefs = maps.Clone(t.ExternalRefs)
	}
	return cp
}

// CloneSnapshot 返回 SessionSnapshot 的深拷贝，防止调用方与后台线程共享可变切片或指针。
func CloneSnapshot(s SessionSnapshot) SessionSnapshot {
	cp := s
	if s.Tributaries != nil {
		cp.Tributaries = make([]TributarySnapshot, len(s.Tributaries))
		for i, tr := range s.Tributaries {
			cp.Tributaries[i] = cloneTributary(tr)
		}
	}
	cp.PendingActions = slices.Clone(s.PendingActions)
	return cp
}

func upsertTributary(list []TributarySnapshot, next TributarySnapshot) []TributarySnapshot {
	for i := range list {
		if list[i].TributaryID == next.TributaryID {
			out := slices.Clone(list)
			out[i] = cloneTributary(next)
			return out
		}
	}
	out := make([]TributarySnapshot, 0, len(list)+1)
	out = append(out, cloneTributary(next))
	out = append(out, list...)
	return out
}

func findTributary(list []TributarySnapshot, id string) (TributarySnapshot, bool) {
	for _, tr := range list {
		if tr.TributaryID == id {
			return tr, true
		}
	}
	return TributarySnapshot{}, false
}

func invalidateOldCandidateActions(actions []PendingAction, tribID, newSHA string) ([]PendingAction, int) {
	if tribID == "" || newSHA == "" {
		return actions, 0
	}
	kept := make([]PendingAction, 0, len(actions))
	dropped := 0
	for _, pa := range actions {
		if pa.TributaryID == tribID && pa.CandidateSHA != "" && pa.CandidateSHA != newSHA {
			dropped++
			continue
		}
		kept = append(kept, pa)
	}
	if dropped == 0 {
		return actions, 0
	}
	return kept, dropped
}

func applyLifecycleDelta(list []TributarySnapshot, tribID string, ev StateDeltaEvent) ([]TributarySnapshot, bool) {
	existing, hasExisting := findTributary(list, tribID)
	evAttempt := ev.AttemptID
	if evAttempt == "" && ev.Lifecycle != nil {
		evAttempt = ev.Lifecycle.AttemptID
	}
	if hasExisting && IsStaleAttemptEvent(existing.AttemptID, evAttempt) {
		return list, true
	}
	if !hasExisting || ev.Lifecycle == nil {
		return list, false
	}
	outcome := existing.ExecutorOutcome
	switch ev.Lifecycle.Kind {
	case LifecycleExited, LifecycleFailed, LifecycleCancelled:
		outcome = string(ev.Lifecycle.Kind)
	}
	updated := cloneTributary(existing)
	updated.LastLifecycle = cloneLifecycle(ev.Lifecycle)
	updated.ExecutorExited = existing.ExecutorExited || outcome != ""
	updated.ExecutorOutcome = outcome
	return upsertTributary(list, updated), false
}

func applyTributaryDelta(list []TributarySnapshot, tribID string, ev StateDeltaEvent) ([]TributarySnapshot, string, bool) {
	existing, hasExisting := findTributary(list, tribID)
	if hasExisting && existing.AttemptSeq > 0 && ev.Tributary.AttemptSeq > 0 && ev.Tributary.AttemptSeq < existing.AttemptSeq {
		return list, "", true
	}
	candSHA := ev.CandidateSHA
	if candSHA == "" {
		candSHA = ev.Tributary.CandidateSHA
	}
	return upsertTributary(list, *ev.Tributary), candSHA, false
}

// ApplyStateDelta 为纯函数式权威状态增量调和器（L0 单一真源，零 I/O）：
//   - 会话不匹配或 version == 0 / version <= local -> DeltaDrop
//   - version > local + 1 -> DeltaResync (NeedsResync: true)
//   - 旧 attempt_id 迟到生命周期事件或更低 attempt_seq -> 忽略内容、推进版本号、标记 StaleAttemptDropped
//   - PendingActions 为 nil 指针时保留本地待办；非 nil 指针（含空切片）整体替换
//   - ExecutorExited 仅更新运行终态事实，绝不改写 Acceptance.AllRequiredPassed / GateEligible
func ApplyStateDelta(cur SessionSnapshot, ev StateDeltaEvent) ReconcileOutcome {
	if ev.SessionID != cur.SessionID {
		return ReconcileOutcome{Action: DeltaDrop, Snapshot: CloneSnapshot(cur)}
	}
	switch ShouldApplyStateDelta(cur.StateVersion, ev.StateVersion) {
	case DeltaDrop:
		return ReconcileOutcome{Action: DeltaDrop, Snapshot: CloneSnapshot(cur)}
	case DeltaResync:
		return ReconcileOutcome{Action: DeltaResync, NeedsResync: true, Snapshot: CloneSnapshot(cur)}
	}

	next := CloneSnapshot(cur)
	staleDropped := false
	newCandSHA := ev.CandidateSHA

	if ev.TributaryID != "" {
		switch {
		case ev.Kind == StateDeltaLifecycle:
			next.Tributaries, staleDropped = applyLifecycleDelta(next.Tributaries, ev.TributaryID, ev)
		case ev.Tributary != nil:
			var resolvedSHA string
			next.Tributaries, resolvedSHA, staleDropped = applyTributaryDelta(next.Tributaries, ev.TributaryID, ev)
			if resolvedSHA != "" {
				newCandSHA = resolvedSHA
			}
		}
	}

	next.StateVersion = ev.StateVersion
	if staleDropped {
		return ReconcileOutcome{
			Action:              DeltaDrop,
			StaleAttemptDropped: true,
			Snapshot:            next,
		}
	}

	pending := next.PendingActions
	if ev.PendingActions != nil && *ev.PendingActions != nil {
		if len(*ev.PendingActions) == 0 {
			pending = []PendingAction{}
		} else {
			pending = slices.Clone(*ev.PendingActions)
		}
	}
	invalidated := 0
	if newCandSHA != "" && ev.TributaryID != "" {
		pending, invalidated = invalidateOldCandidateActions(pending, ev.TributaryID, newCandSHA)
	}
	next.PendingActions = pending

	return ReconcileOutcome{
		Action:             DeltaApply,
		InvalidatedActions: invalidated,
		Snapshot:           next,
	}
}
