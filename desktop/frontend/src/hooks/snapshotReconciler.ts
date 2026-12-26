import type { SessionSnapshot, StateDeltaEvent, TributarySnapshot } from "../sessionTypes.ts";

export interface ReconcileOutcome {
  action: "drop" | "apply" | "resync";
  needsResync: boolean;
  snapshot: SessionSnapshot;
}

export function shouldDropAttemptEvent(currentAttemptId: string, eventAttemptId: string): boolean {
  if (!currentAttemptId || !eventAttemptId) return false;
  return currentAttemptId !== eventAttemptId;
}

function updateTributaryList(
  list: TributarySnapshot[],
  nextItem: TributarySnapshot
): TributarySnapshot[] {
  const idx = list.findIndex((t) => t.tributary_id === nextItem.tributary_id);
  if (idx < 0) return [nextItem, ...list];
  const copy = [...list];
  copy[idx] = nextItem;
  return copy;
}

/**
 * 纯函数式权威状态增量调和器：
 * - state_version <= localVersion -> 丢弃（去重/防旧覆盖）；
 * - state_version > localVersion + 1 -> 触发只读快照全量重同步；
 * - 旧 attempt_id 的迟到生命周期事件 -> 忽略，仅推进版本号。
 */
export function applyStateDelta(
  current: SessionSnapshot,
  event: StateDeltaEvent
): ReconcileOutcome {
  if (!event || event.session_id !== current.session_id) {
    return { action: "drop", needsResync: false, snapshot: current };
  }
  const eventVersion = event.state_version || 0;
  if (eventVersion === 0 || eventVersion <= current.state_version) {
    return { action: "drop", needsResync: false, snapshot: current };
  }
  if (eventVersion > current.state_version + 1) {
    return { action: "resync", needsResync: true, snapshot: current };
  }

  let nextTribs = current.tributaries;
  let staleDropped = false;
  let newCandSha = event.candidate_sha ?? "";

  if (event.tributary_id) {
    const existing = nextTribs.find((t) => t.tributary_id === event.tributary_id);
    if (event.kind === "lifecycle") {
      if (
        existing &&
        shouldDropAttemptEvent(existing.attempt_id ?? "", event.attempt_id || event.lifecycle?.attempt_id || "")
      ) {
        staleDropped = true;
      } else if (event.lifecycle && existing) {
        const outcome =
          event.lifecycle.kind === "exited" ||
          event.lifecycle.kind === "failed" ||
          event.lifecycle.kind === "cancelled"
            ? event.lifecycle.kind
            : existing.executor_outcome;
        nextTribs = updateTributaryList(nextTribs, {
          ...existing,
          last_lifecycle: event.lifecycle,
          executor_exited: existing.executor_exited || Boolean(outcome),
          executor_outcome: outcome
        });
      }
    } else if (event.tributary) {
      const existingSeq = existing?.attempt_seq ?? 0;
      const incomingSeq = event.tributary.attempt_seq ?? 0;
      if (existing && existingSeq > 0 && incomingSeq > 0 && incomingSeq < existingSeq) {
        staleDropped = true;
      } else {
        if (!newCandSha) {
          newCandSha = event.tributary.candidate_sha ?? "";
        }
        nextTribs = updateTributaryList(nextTribs, event.tributary);
      }
    }
  }

  let nextPending = current.pending_actions;
  if (!staleDropped) {
    nextPending = Array.isArray(event.pending_actions)
      ? [...event.pending_actions]
      : [...current.pending_actions];
    if (newCandSha && event.tributary_id) {
      nextPending = nextPending.filter(
        (pa) => !(pa.tributary_id === event.tributary_id && pa.candidate_sha && pa.candidate_sha !== newCandSha)
      );
    }
  }

  const updated: SessionSnapshot = {
    ...current,
    state_version: eventVersion,
    tributaries: nextTribs,
    pending_actions: nextPending
  };
  return {
    action: staleDropped ? "drop" : "apply",
    needsResync: false,
    snapshot: updated
  };
}
