package trial

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEvidence(t *testing.T) {
	w := prepared(t)
	task, e := json.Marshal(w.Task)
	must(t, e)
	put(t, w.Out, "task.json", string(task))
	ctx := t.Context()
	for n, want := range []string{"rejected", "accepted"} {
		if n > 0 {
			put(t, w.Builder, "p.go", fixed)
			_, e := w.Commit(ctx, w.parent)
			must(t, e)
		}
		k := key(w, n+1)
		k.SpecSHA256 = sum(task)
		p, e := w.Verify(ctx, k)
		must(t, e)
		if p.Outcome != want {
			t.Fatalf("%+v", p)
		}
		got, e := ReadEvidence(w.Out, k)
		must(t, e)
		if got != p {
			t.Fatal(got)
		}
		put(t, w.Out, "task.json", "{}")
		if _, e = ReadEvidence(w.Out, k); e == nil {
			t.Fatal("unbound task")
		}
		put(t, w.Out, "task.json", string(task))
		put(t, filepath.Dir(filepath.Join(w.Out, p.Evidence)), "stdout.log", "tamper")
		if _, e = ReadEvidence(w.Out, k); e == nil {
			t.Fatal("tampered")
		}
	}
}
func TestEvents(t *testing.T) {
	for _, c := range []struct {
		s    string
		code int
		want string
	}{
		{"p:start q:start q:run:T p:run:T p:pass:T q:pass:T q:pass p:pass", 0, "accepted"},
		{"p:start q:start q:run:T q:pass:T q:pass p:pass", 0, "blocked"},
		{"p:start p:run:T p:skip:T p:pass", 0, "blocked"},
		{"p:start p:run:T p:pass:T", 0, "blocked"},
		{"p:start p:run:T p:fail:T p:fail", 1, "rejected"},
		{"p:start p:fail", 1, "blocked"},
		{"p:start p:run:T p:fail:T p:fail q:start q:fail", 1, "blocked"},
		{"p:start p:run:T p:pass:T p:pass", 1, "blocked"},
	} {
		var b strings.Builder
		for _, x := range strings.Fields(c.s) {
			parts := strings.Split(x+":", ":")
			fmt.Fprintf(&b, "{\"Package\":%q,\"Action\":%q,\"Test\":%q}\n", parts[0], parts[1], parts[2])
		}
		got := classify([]byte(b.String()), "p", "T", c.code)
		if got.Outcome != c.want {
			t.Errorf("%s: %+v", c.s, got)
		}
	}
}
func TestEvidenceFailure(t *testing.T) {
	w := prepared(t)
	must(t, os.Mkdir(filepath.Join(w.Out, "attempts"), 0700))
	put(t, w.Out, "attempts/1", "occupied")
	if _, e := w.Verify(t.Context(), key(w, 1)); e == nil {
		t.Fatal("occupied")
	}
}
func TestTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Nanosecond)
	defer cancel()
	<-ctx.Done()
	code, reason := runTests(ctx, t.TempDir(), os.Stdout, os.Stderr)
	if code != nil || reason != "timeout" {
		t.Fatal(reason)
	}
}

func TestDirtyAfterTest(t *testing.T) {
	w := prepared(t)
	put(t, w.Builder, "p.go", "package p\nimport \"os\"\nfunc F()int{if err:=os.WriteFile(\"junk\",[]byte(\"dirty\"),0600);err!=nil{panic(err)};return 2}\n")
	_, e := w.Commit(t.Context(), w.parent)
	must(t, e)
	p, e := w.Verify(t.Context(), key(w, 1))
	must(t, e)
	if p.Outcome != "blocked" || p.Reason != "drift" {
		t.Fatal(p)
	}
}
