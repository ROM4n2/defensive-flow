package controller

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveRepoFileLinkAndEncodeDecode(t *testing.T) {
	repo := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("no"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "internal", "app")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(sub, "session.go")
	if err := os.WriteFile(target, []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rel, line, ok := ResolveRepoFileLink("internal/app/session.go:42:7", repo, repo)
	if !ok || rel != "internal/app/session.go" || line != 42 {
		t.Fatalf("unexpected resolve: rel=%q line=%d ok=%v", rel, line, ok)
	}
	rel2, line2, ok := ResolveRepoFileLink("internal/app/session.go#L18", repo, repo)
	if !ok || rel2 != "internal/app/session.go" || line2 != 18 {
		t.Fatalf("unexpected #L resolve: rel=%q line=%d ok=%v", rel2, line2, ok)
	}
	if _, _, ok := ResolveRepoFileLink("https://example.com/a.go", repo, repo); ok {
		t.Fatal("URL must not resolve as repo file")
	}
	if _, _, ok := ResolveRepoFileLink("../secret.txt", repo, repo); ok {
		t.Fatal("path traversal outside repo must be rejected")
	}
	if _, _, ok := ResolveRepoFileLink("internal/app", repo, repo); ok {
		t.Fatal("directory must not resolve as file link")
	}
	if _, _, ok := ResolveRepoFileLink("internal/app/missing.go:10", repo, repo); ok {
		t.Fatal("missing file must not resolve")
	}

	encoded := EncodeDFSFileLink(rel, line)
	decRel, decLine, decOK := DecodeDFSFileLink(encoded)
	if !decOK || decRel != rel || decLine != line {
		t.Fatalf("round-trip failed: enc=%q dec=%q line=%d ok=%v", encoded, decRel, decLine, decOK)
	}
}

func TestValidateSafeExternalURLMatrix(t *testing.T) {
	allowed := []string{
		"https://example.com",
		"https://github.com/ROM4n2/defensive-flow?tab=readme#top",
		"http://localhost",
		"http://localhost:3000/docs",
		"http://127.0.0.1:8080/health",
		"http://[::1]:5173/",
		"HTTP://LOCALHOST:9000/api",
	}
	for _, raw := range allowed {
		got, ok := ValidateSafeExternalURL(raw)
		if !ok || got == "" {
			t.Errorf("expected allowed URL %q, got ok=%v url=%q", raw, ok, got)
		}
	}

	blocked := []string{
		"",
		"   ",
		"http://example.com",
		"http://localhost.evil.com",
		"http://localhost.evil.com:8080/",
		"http://127.0.0.1.evil.com/",
		"http://127.0.0.2:8080/",
		"http://evil-localhost/",
		"http://localhost./",
		"https:///no-host",
		"https://user:pass@example.com",
		"http://user@localhost:8080",
		"mailto:test@example.com",
		"javascript:alert(1)",
		strings.Join([]string{"file:", "", "", "C:", "sample", "app.exe"}, "/"),
		"data:text/html,<script>alert(1)</script>",
		"ftp://example.com/file",
		"https://example.com\\path",
		"https://example.com/\nfoo",
		"https://example.com/\x00bar",
		"\\\\server\\share\\x.exe",
		"#heading",
	}
	for _, raw := range blocked {
		if got, ok := ValidateSafeExternalURL(raw); ok {
			t.Errorf("expected blocked URL %q, got allowed %q", raw, got)
		}
	}
}

func TestParseSideChatSlashCommandAndCompletion(t *testing.T) {
	cases := []struct {
		input string
		wantQ string
		want  bool
	}{
		{"/btw", "", true},
		{"/side", "", true},
		{"  /btw  这里的锁怎么工作？ ", "这里的锁怎么工作？", true},
		{"/side\t说明一下架构", "说明一下架构", true},
		{"/btwfoo", "", false},
		{"/branch 标题", "", false},
		{"普通消息", "", false},
	}
	for _, tc := range cases {
		q, ok := ParseSideChatSlashCommand(tc.input)
		if ok != tc.want || q != tc.wantQ {
			t.Errorf("ParseSideChatSlashCommand(%q) = (%q, %v), want (%q, %v)", tc.input, q, ok, tc.wantQ, tc.want)
		}
	}

	menu := ResolveCompletion("main", "/bt", nil)
	if menu == nil || len(menu.Items) == 0 || menu.Items[0].ID != "btw" {
		t.Fatalf("expected /btw slash completion, got %+v", menu)
	}
	next, isBuiltin := ApplySlashCompletion("/bt", menu.Items[0])
	if isBuiltin || next != "/btw " {
		t.Fatalf("ApplySlashCompletion(/btw) = (%q, %v), want (\"/btw \", false)", next, isBuiltin)
	}
}
