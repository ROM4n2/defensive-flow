package app

import (
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
)

func TestNewServiceWithDepsUsesInjectedPorts(t *testing.T) {
	runParallel(t)
	reg := executor.NewProfileRegistry()
	ext := NewWorkbenchExtensionRegistry()
	ext.Register(ExtensionManifest{ID: "custom.ext", Name: "Custom", Version: "1.0.0"})

	svc := newIsolatedTestService(t, Dependencies{
		Profiles:   reg,
		Extensions: ext,
	})
	if len(svc.ListExtensions().Manifests) != 1 || svc.ListExtensions().Manifests[0].ID != "custom.ext" {
		t.Fatalf("expected injected extension registry, got %+v", svc.ListExtensions())
	}
	if got := svc.ProbeAgents(t.Context()); len(got) != 0 {
		t.Fatalf("expected empty injected profile registry, got %+v", got)
	}
}
