package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDiagLogRecordReadTailTruncateAndIsolation(t *testing.T) {
	runParallel(t)
	svc, cfgDir, _ := newIsolatedCatalogService(t)

	empty, err := svc.ReadDiagLog(DiagLogReadRequest{})
	if err != nil {
		t.Fatalf("ReadDiagLog on missing file failed: %v", err)
	}
	wantPath := filepath.Join(cfgDir, "logs", diagLogFileName)
	if normalizeCatalogPath(empty.LogPath) != normalizeCatalogPath(wantPath) {
		t.Fatalf("expected diag log path %q, got %q", wantPath, empty.LogPath)
	}
	if len(empty.Entries) != 0 || empty.ErrorCount != 0 {
		t.Fatalf("expected empty diag log view, got %+v", empty)
	}

	svc.RecordDiagEvent(DiagLogEntry{
		Source:     "bridge",
		Op:         "Init",
		DurationMs: 12,
		OK:         true,
		Meta:       map[string]string{"repo": filepath.Join(cfgDir, "demo") + "\r\nline2"},
	})
	svc.RecordDiagEvent(DiagLogEntry{
		Source:     "bridge",
		Op:         "Init",
		DurationMs: 25,
		OK:         false,
		Code:       "input",
		Message:    "输出目录父路径无效",
		Detail:     strings.Repeat("x", maxDiagDetailBytes+300),
	})
	svc.RecordDiagEvent(DiagLogEntry{
		Source:  "frontend",
		Op:      "window.error",
		OK:      false,
		Message: "boom",
	})

	view, err := svc.ReadDiagLog(DiagLogReadRequest{Limit: 2})
	if err != nil {
		t.Fatalf("ReadDiagLog failed: %v", err)
	}
	if view.ErrorCount != 2 {
		t.Fatalf("expected total error count=2 across full file, got %d", view.ErrorCount)
	}
	if len(view.Entries) != 2 {
		t.Fatalf("expected tail limit=2 entries, got %d", len(view.Entries))
	}
	if len(view.Entries[0].Detail) != maxDiagDetailBytes {
		t.Fatalf("expected truncated detail length=%d, got %d", maxDiagDetailBytes, len(view.Entries[0].Detail))
	}
	if view.Entries[1].Source != "frontend" || view.Entries[1].Level != "error" {
		t.Fatalf("unexpected latest entry: %+v", view.Entries[1])
	}

	// 混入一行损坏 JSON 不应阻断其余条目解析。
	f, err := os.OpenFile(wantPath, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("{corrupt-line\n")
	_ = f.Close()

	afterCorrupt, err := svc.ReadDiagLog(DiagLogReadRequest{Limit: 10})
	if err != nil {
		t.Fatalf("ReadDiagLog should tolerate corrupt line: %v", err)
	}
	if len(afterCorrupt.Entries) != 3 {
		t.Fatalf("expected 3 valid entries, got %d", len(afterCorrupt.Entries))
	}
	if strings.Contains(afterCorrupt.Entries[0].Meta["repo"], "\n") || strings.Contains(afterCorrupt.Entries[0].Meta["repo"], "\r") {
		t.Fatalf("meta CR/LF must be sanitized: %q", afterCorrupt.Entries[0].Meta["repo"])
	}
}

func TestDiagLogRotationAndExport(t *testing.T) {
	runParallel(t)
	dir := t.TempDir()
	logPath := filepath.Join(dir, "logs", diagLogFileName)
	store := &FileDiagLogStore{
		path:     logPath,
		maxBytes: 220,
	}
	svc := newIsolatedTestService(t, Dependencies{DiagLog: store})

	for i := 0; i < 6; i++ {
		svc.RecordDiagEvent(DiagLogEntry{
			Timestamp: time.Date(2026, 12, 21, 0, 0, i, 0, time.UTC),
			Source:    "bridge",
			Op:        "InspectRepo",
			OK:        i%2 == 0,
			Message:   strings.Repeat("m", 80),
		})
	}

	backupPath := filepath.Join(dir, "logs", diagLogBackupName)
	if _, err := os.Stat(backupPath); err != nil {
		t.Fatalf("expected rotated backup log %q to exist: %v", backupPath, err)
	}

	// 默认路径导出到日志目录。
	expDefault, err := svc.ExportDiagLog("")
	if err != nil {
		t.Fatalf("ExportDiagLog default path failed: %v", err)
	}
	if !strings.HasPrefix(normalizeCatalogPath(expDefault.ExportPath), normalizeCatalogPath(filepath.Dir(logPath))) {
		t.Fatalf("expected default export inside log dir %q, got %q", filepath.Dir(logPath), expDefault.ExportPath)
	}
	if expDefault.EntryCount == 0 || expDefault.TotalBytes == 0 {
		t.Fatalf("expected non-empty default export: %+v", expDefault)
	}

	// 显式路径导出。
	explicit := filepath.Join(dir, "exports", "diag.jsonl")
	expExplicit, err := svc.ExportDiagLog(explicit)
	if err != nil {
		t.Fatalf("ExportDiagLog explicit path failed: %v", err)
	}
	if normalizeCatalogPath(expExplicit.ExportPath) != normalizeCatalogPath(explicit) {
		t.Fatalf("expected explicit export path %q, got %q", explicit, expExplicit.ExportPath)
	}
	if _, err := os.Stat(explicit); err != nil {
		t.Fatalf("expected explicit export file to exist: %v", err)
	}
}
