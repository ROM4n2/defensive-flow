package views

import (
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/egoist/mygo/ui"
)

func setBoolEntry(sig *ui.Signal[map[string]bool], key string, val bool) {
	next := cloneBoolMap(sig.Peek())
	if val {
		next[key] = true
	} else {
		delete(next, key)
	}
	sig.Set(next)
}

func setStringEntry(sig *ui.Signal[map[string]string], key, val string) {
	next := cloneStringMap(sig.Peek())
	if val != "" {
		next[key] = val
	} else {
		delete(next, key)
	}
	sig.Set(next)
}

func cloneBoolMap(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in)+1)
	maps.Copy(out, in)
	return out
}

func cloneStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in)+1)
	maps.Copy(out, in)
	return out
}

func cloneIntMap(in map[string]int) map[string]int {
	out := make(map[string]int, len(in)+1)
	maps.Copy(out, in)
	return out
}

func cloneStreamMap(in map[string]controller.LaneStreamState) map[string]controller.LaneStreamState {
	out := make(map[string]controller.LaneStreamState, len(in)+1)
	maps.Copy(out, in)
	return out
}

func shortRelativeTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	diff := time.Since(t)
	if diff < time.Minute {
		return "刚刚"
	}
	if diff < time.Hour {
		return fmt.Sprintf("%dm", int(diff/time.Minute))
	}
	if diff < 24*time.Hour {
		return fmt.Sprintf("%dh", int(diff/time.Hour))
	}
	return fmt.Sprintf("%dd", int(diff/(24*time.Hour)))
}

func baseRepoName(repo string) string {
	cleaned := strings.TrimRight(strings.ReplaceAll(repo, "\\", "/"), "/")
	if idx := strings.LastIndexByte(cleaned, '/'); idx >= 0 && idx+1 < len(cleaned) {
		return cleaned[idx+1:]
	}
	return repo
}
