package app

import (
	"encoding/json"
	"testing"
)

type sampleProtocolData struct {
	Value string `json:"value"`
}

func TestEnvelopeSerializationAndConstructors(t *testing.T) {
	runParallel(t)
	success := NewSuccessEnvelope("wb inspect", sampleProtocolData{Value: "ok"})
	if success.ProtocolVersion != 1 {
		t.Fatalf("unexpected protocol version: %+v", success)
	}
	if !success.OK || success.Command != "wb inspect" || success.Data == nil || success.Data.Value != "ok" || success.Error != nil {
		t.Fatalf("unexpected success envelope: %+v", success)
	}
	rawSuccess, err := json.Marshal(success)
	if err != nil {
		t.Fatal(err)
	}
	var successJSON map[string]any
	if err := json.Unmarshal(rawSuccess, &successJSON); err != nil {
		t.Fatalf("invalid success envelope json: %v\n%s", err, rawSuccess)
	}
	if successJSON["protocol_version"] != float64(1) || successJSON["ok"] != true || successJSON["command"] != "wb inspect" {
		t.Fatalf("unexpected success envelope keys: %s", rawSuccess)
	}
	if _, ok := successJSON["error"]; ok {
		t.Fatalf("success envelope must omit error: %s", rawSuccess)
	}
	data, ok := successJSON["data"].(map[string]any)
	if !ok || data["value"] != "ok" {
		t.Fatalf("unexpected success data: %s", rawSuccess)
	}

	snapshot := sampleProtocolData{Value: "latest-view"}
	origErr := &AppError{Code: "executor", Message: "执行失败", Detail: "exit 1", LogPath: "/tmp/claude-1.local.log"}
	failed := NewErrorEnvelope("wb step", &snapshot, origErr)
	if failed.ProtocolVersion != ProtocolVersion || failed.OK || failed.Command != "wb step" {
		t.Fatalf("unexpected failure envelope: %+v", failed)
	}
	if failed.Data == nil || failed.Data.Value != "latest-view" || failed.Error == nil {
		t.Fatalf("failure envelope must keep data and error: %+v", failed)
	}
	if failed.Error.SuggestedAction != ActionInspectLogs {
		t.Fatalf("expected executor default suggested action inspect_logs, got %+v", failed.Error)
	}
	if origErr.SuggestedAction != "" {
		t.Fatalf("NewErrorEnvelope must not mutate caller error: %+v", origErr)
	}
	rawFailed, err := json.Marshal(failed)
	if err != nil {
		t.Fatal(err)
	}
	var failedJSON map[string]any
	if err := json.Unmarshal(rawFailed, &failedJSON); err != nil {
		t.Fatalf("invalid failure envelope json: %v\n%s", err, rawFailed)
	}
	if failedJSON["protocol_version"] != float64(1) || failedJSON["ok"] != false || failedJSON["command"] != "wb step" {
		t.Fatalf("unexpected failure envelope keys: %s", rawFailed)
	}
	failedData, ok := failedJSON["data"].(map[string]any)
	if !ok || failedData["value"] != "latest-view" {
		t.Fatalf("failure envelope missing data: %s", rawFailed)
	}
	errObject, ok := failedJSON["error"].(map[string]any)
	if !ok || errObject["code"] != "executor" || errObject["suggested_action"] != "inspect_logs" || errObject["log_path"] != "/tmp/claude-1.local.log" {
		t.Fatalf("failure envelope error mismatch: %s", rawFailed)
	}

	noData := NewErrorEnvelope[sampleProtocolData]("wb confirm", nil, &AppError{Code: "input", Message: "参数无效"})
	if noData.OK || noData.Data != nil || noData.Error == nil || noData.Error.SuggestedAction != ActionFixInput {
		t.Fatalf("unexpected no-data error envelope: %+v", noData)
	}
	rawNoData, err := json.Marshal(noData)
	if err != nil {
		t.Fatal(err)
	}
	var noDataJSON map[string]any
	if err := json.Unmarshal(rawNoData, &noDataJSON); err != nil {
		t.Fatalf("invalid no-data envelope json: %v\n%s", err, rawNoData)
	}
	if _, ok := noDataJSON["data"]; ok {
		t.Fatalf("nil data must be omitted: %s", rawNoData)
	}
	errObject, ok = noDataJSON["error"].(map[string]any)
	if !ok || errObject["suggested_action"] != "fix_input" {
		t.Fatalf("no-data error missing suggested_action: %s", rawNoData)
	}
}

func TestNormalizeAppError(t *testing.T) {
	runParallel(t)
	if got := NormalizeAppError(nil); got != nil {
		t.Fatalf("nil error should stay nil, got %+v", got)
	}
	orig := &AppError{Code: "git", Message: "仓库不可读"}
	normalized := NormalizeAppError(orig)
	if normalized == nil || normalized.SuggestedAction != ActionRefresh {
		t.Fatalf("expected filled refresh action, got %+v", normalized)
	}
	if normalized == orig {
		t.Fatalf("NormalizeAppError must return a copy")
	}
	if orig.SuggestedAction != "" {
		t.Fatalf("NormalizeAppError must not mutate caller error: %+v", orig)
	}
	preset := &AppError{Code: "git", Message: "自定义", SuggestedAction: ActionInspectLogs}
	if got := NormalizeAppError(preset); got.SuggestedAction != ActionInspectLogs {
		t.Fatalf("preset action must be preserved, got %+v", got)
	}
}

func TestDefaultSuggestedActionMappingTable(t *testing.T) {
	runParallel(t)
	actionValues := map[SuggestedAction]string{
		ActionNone:        "none",
		ActionRefresh:     "refresh",
		ActionConfirmTask: "confirm_task",
		ActionExecuteStep: "execute_step",
		ActionReviewGate:  "review_gate",
		ActionInspectDiff: "inspect_diff",
		ActionInspectLogs: "inspect_logs",
		ActionUnlockStale: "unlock_stale",
		ActionFixInput:    "fix_input",
	}
	for action, want := range actionValues {
		if string(action) != want {
			t.Fatalf("suggested action %q has value %q, want %q", action, string(action), want)
		}
	}

	mapping := map[string]SuggestedAction{
		"input":           ActionFixInput,
		"git":             ActionRefresh,
		"executor":        ActionInspectLogs,
		"timeout":         ActionInspectLogs,
		"process":         ActionInspectLogs,
		"build_error":     ActionInspectLogs,
		"incomplete":      ActionInspectLogs,
		"evidence":        ActionInspectLogs,
		"drift":           ActionRefresh,
		"attempt_limit":   ActionReviewGate,
		"user_returned":   ActionNone,
		"cancelled":       ActionNone,
		"run_locked":      ActionRefresh,
		"lock_active":     ActionRefresh,
		"stale_candidate": ActionRefresh,
		"stale_gate":      ActionRefresh,
	}
	for code, want := range mapping {
		if got := DefaultSuggestedAction(code); got != want {
			t.Fatalf("DefaultSuggestedAction(%q) = %q, want %q", code, got, want)
		}
	}
	if got := DefaultSuggestedAction("unknown_code"); got != ActionNone {
		t.Fatalf("unknown code should map to none, got %q", got)
	}
	if got := DefaultSuggestedAction(""); got != ActionNone {
		t.Fatalf("empty code should map to none, got %q", got)
	}

	err := appErr("stale_candidate", "候选已过期", "want=a got=b", "", true)
	if err.SuggestedAction != ActionRefresh {
		t.Fatalf("appErr must fill mapped suggested action, got %+v", err)
	}
}
