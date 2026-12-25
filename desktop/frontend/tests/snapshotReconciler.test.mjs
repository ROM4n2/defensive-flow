import test from "node:test";
import assert from "node:assert/strict";
import { applyStateDelta, shouldDropAttemptEvent } from "../src/hooks/snapshotReconciler.ts";

function baseSnapshot(version = 10) {
  return {
    schema_version: 1,
    session_id: "sess-1",
    state_version: version,
    generated_at: "2026-12-25T00:00:00Z",
    main_phase: "idle",
    tributaries: [
      {
        tributary_id: "trib-1",
        title: "t1",
        worker_profile: "codex-cli",
        phase: "awaiting_manual",
        attempt_id: "att-0002",
        candidate_sha: "2222222222222222222222222222222222222222",
        executor_exited: true,
        executor_outcome: "exited",
        updated_at: "2026-12-25T00:00:00Z"
      }
    ],
    pending_actions: [
      {
        action_id: "manual:trib-1:c1",
        kind: "manual_criterion",
        tributary_id: "trib-1",
        attempt_id: "att-0002",
        candidate_sha: "2222222222222222222222222222222222222222",
        spec_version: 1,
        criterion_id: "c1",
        title: "Manual C1"
      }
    ]
  };
}

test("drops duplicate and stale events", () => {
  const snap = baseSnapshot(10);
  const dup = applyStateDelta(snap, {
    session_id: "sess-1",
    state_version: 10,
    kind: "pending_changed",
    pending_actions: [],
    timestamp: "2026-12-25T00:00:01Z"
  });
  assert.equal(dup.action, "drop");
  assert.equal(dup.needsResync, false);
  assert.equal(dup.snapshot.pending_actions.length, 1);

  const stale = applyStateDelta(snap, {
    session_id: "sess-1",
    state_version: 8,
    kind: "pending_changed",
    pending_actions: [],
    timestamp: "2026-12-25T00:00:01Z"
  });
  assert.equal(stale.action, "drop");
  assert.equal(stale.needsResync, false);
});

test("signals gap resync when event skips versions", () => {
  const snap = baseSnapshot(10);
  const res = applyStateDelta(snap, {
    session_id: "sess-1",
    state_version: 12,
    kind: "tributary_changed",
    timestamp: "2026-12-25T00:00:02Z"
  });
  assert.equal(res.action, "resync");
  assert.equal(res.needsResync, true);
  assert.equal(res.snapshot.state_version, 10);
});

test("applies sequential event and removes revoked pending actions", () => {
  const snap = baseSnapshot(10);
  const res = applyStateDelta(snap, {
    session_id: "sess-1",
    state_version: 11,
    kind: "tributary_changed",
    tributary_id: "trib-1",
    attempt_id: "att-0002",
    tributary: {
      ...snap.tributaries[0],
      phase: "ready_to_absorb"
    },
    pending_actions: [],
    timestamp: "2026-12-25T00:00:02Z"
  });
  assert.equal(res.action, "apply");
  assert.equal(res.needsResync, false);
  assert.equal(res.snapshot.state_version, 11);
  assert.equal(res.snapshot.tributaries[0].phase, "ready_to_absorb");
  assert.equal(res.snapshot.pending_actions.length, 0);
});

test("drops late lifecycle event from superseded attempt", () => {
  assert.equal(shouldDropAttemptEvent("att-0002", "att-0001"), true);
  assert.equal(shouldDropAttemptEvent("att-0002", "att-0002"), false);
  assert.equal(shouldDropAttemptEvent("", "att-0001"), false);

  const snap = baseSnapshot(10);
  const res = applyStateDelta(snap, {
    session_id: "sess-1",
    state_version: 11,
    kind: "lifecycle",
    tributary_id: "trib-1",
    attempt_id: "att-0001",
    lifecycle: {
      seq: 99,
      attempt_id: "att-0001",
      kind: "failed",
      timestamp: "2026-12-25T00:00:03Z"
    },
    timestamp: "2026-12-25T00:00:03Z"
  });
  assert.equal(res.action, "drop");
  assert.equal(res.snapshot.state_version, 11);
  assert.equal(res.snapshot.tributaries[0].attempt_id, "att-0002");
  assert.equal(res.snapshot.tributaries[0].last_lifecycle, undefined);
});

test("ignores delta for different session", () => {
  const snap = baseSnapshot(10);
  const res = applyStateDelta(snap, {
    session_id: "other-sess",
    state_version: 11,
    kind: "pending_changed",
    pending_actions: [],
    timestamp: "2026-12-25T00:00:03Z"
  });
  assert.equal(res.action, "drop");
  assert.equal(res.needsResync, false);
  assert.equal(res.snapshot.state_version, 10);
});

test("advances tributary to newer attempt_seq and drops regressive attempt_seq", () => {
  const snap = baseSnapshot(10);
  snap.tributaries[0].attempt_id = "att-0001";
  snap.tributaries[0].attempt_seq = 1;

  const advanced = applyStateDelta(snap, {
    session_id: "sess-1",
    state_version: 11,
    kind: "tributary_changed",
    tributary_id: "trib-1",
    attempt_id: "att-0002",
    tributary: {
      ...snap.tributaries[0],
      attempt_id: "att-0002",
      attempt_seq: 2,
      phase: "running"
    },
    pending_actions: [],
    timestamp: "2026-12-25T00:00:04Z"
  });
  assert.equal(advanced.action, "apply");
  assert.equal(advanced.snapshot.tributaries[0].attempt_id, "att-0002");
  assert.equal(advanced.snapshot.tributaries[0].attempt_seq, 2);
  assert.equal(advanced.snapshot.tributaries[0].phase, "running");

  const regressed = applyStateDelta(advanced.snapshot, {
    session_id: "sess-1",
    state_version: 12,
    kind: "tributary_changed",
    tributary_id: "trib-1",
    attempt_id: "att-0001",
    tributary: {
      ...snap.tributaries[0],
      attempt_id: "att-0001",
      attempt_seq: 1,
      phase: "failed"
    },
    timestamp: "2026-12-25T00:00:05Z"
  });
  assert.equal(regressed.action, "drop");
  assert.equal(regressed.snapshot.tributaries[0].attempt_id, "att-0002");
  assert.equal(regressed.snapshot.tributaries[0].attempt_seq, 2);

  const staleLifecycle = applyStateDelta(advanced.snapshot, {
    session_id: "sess-1",
    state_version: 12,
    kind: "lifecycle",
    tributary_id: "trib-1",
    attempt_id: "att-0001",
    lifecycle: {
      seq: 5,
      attempt_id: "att-0001",
      kind: "failed",
      timestamp: "2026-12-25T00:00:05Z"
    },
    timestamp: "2026-12-25T00:00:05Z"
  });
  assert.equal(staleLifecycle.action, "drop");
  assert.equal(staleLifecycle.snapshot.tributaries[0].attempt_id, "att-0002");
});
