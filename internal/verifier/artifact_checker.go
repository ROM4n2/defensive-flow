package verifier

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// ErrArtifactEscape 表示产物路径或 glob 越界、引用 .git 或经符号链接逃逸检出根目录（永久错误）。
var ErrArtifactEscape = errors.New("artifact path escapes worktree")

// ArtifactChecker 在独立检出内校验精确相对路径或 doublestar ** glob 产物及其字节/SHA-256 约束。
type ArtifactChecker struct{}

// NewArtifactChecker 创建产物检查器。
func NewArtifactChecker() *ArtifactChecker { return &ArtifactChecker{} }

func (*ArtifactChecker) Kind() workflow.CriterionKind { return workflow.CriterionKindArtifact }

func validateArtifactRel(rel string) error {
	if err := workflow.ValidateScopePath(rel); err != nil {
		return fmt.Errorf("%w: %v", ErrArtifactEscape, err)
	}
	for _, seg := range strings.Split(rel, "/") {
		if strings.EqualFold(seg, ".git") {
			return fmt.Errorf("%w: .git reference in %q", ErrArtifactEscape, rel)
		}
	}
	return nil
}

func canonicalDir(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", fmt.Errorf("empty worktree dir")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("not a directory: %s", dir)
	}
	return filepath.EvalSymlinks(abs)
}

func pathWithin(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func checkArtifactFile(root, rel string, minBytes int64, expectedSHA string) (workflow.CriterionStatus, string, error) {
	if err := validateArtifactRel(rel); err != nil {
		return "", "", err
	}
	full := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Lstat(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return workflow.CriterionStatusFailed, "artifact missing: " + rel, nil
		}
		return "", "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(full)
		if err != nil {
			return "", "", fmt.Errorf("%w: dangling symlink %q", ErrArtifactEscape, rel)
		}
		if !pathWithin(root, resolved) {
			return "", "", fmt.Errorf("%w: symlink %q resolves outside worktree", ErrArtifactEscape, rel)
		}
		info, err = os.Lstat(resolved)
		if err != nil {
			return "", "", err
		}
	}
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return workflow.CriterionStatusFailed, "artifact missing: " + rel, nil
		}
		return "", "", err
	}
	if !pathWithin(root, resolved) {
		return "", "", fmt.Errorf("%w: %q resolves outside worktree", ErrArtifactEscape, rel)
	}
	if !info.Mode().IsRegular() {
		return workflow.CriterionStatusFailed, "artifact is not a regular file: " + rel, nil
	}
	size := info.Size()
	if minBytes > 0 && size < minBytes {
		return workflow.CriterionStatusFailed, fmt.Sprintf("artifact too small: %s (%d < %d bytes)", rel, size, minBytes), nil
	}
	if expectedSHA != "" {
		digest, err := fileSHA256(resolved)
		if err != nil {
			return "", "", err
		}
		if digest != expectedSHA {
			return workflow.CriterionStatusFailed, fmt.Sprintf("artifact sha256 mismatch: %s (got %s want %s)", rel, digest, expectedSHA), nil
		}
		return workflow.CriterionStatusPassed, fmt.Sprintf("artifact ok: %s (%d bytes sha256=%s)", rel, size, digest), nil
	}
	return workflow.CriterionStatusPassed, fmt.Sprintf("artifact ok: %s (%d bytes)", rel, size), nil
}

func globArtifacts(root, pattern string) ([]string, error) {
	if err := validateArtifactRel(pattern); err != nil {
		return nil, err
	}
	matches, err := doublestar.Glob(os.DirFS(root), pattern)
	if err != nil {
		return nil, fmt.Errorf("artifact glob %q: %w", pattern, err)
	}
	sort.Strings(matches)
	return matches, nil
}

func (c *ArtifactChecker) Check(ctx context.Context, criterion workflow.CriterionSpec, eval CriterionContext) (workflow.CriterionEvidence, error) {
	ev := baseCriterionEvidence(criterion, eval)
	if ctx.Err() != nil {
		ev.Status = workflow.CriterionStatusBlocked
		ev.Summary = "cancelled"
		return ev, nil
	}
	if (criterion.ArtifactPath == "") == (criterion.ArtifactGlob == "") {
		return ev, fmt.Errorf("criterion %q: artifact kind requires exactly one of artifact_path or artifact_glob", criterion.ID)
	}
	root, err := canonicalDir(eval.WorktreeDir)
	if err != nil {
		return ev, fmt.Errorf("criterion %q: invalid worktree: %w", criterion.ID, err)
	}
	var matches []string
	if criterion.ArtifactPath != "" {
		matches = []string{criterion.ArtifactPath}
	} else {
		matches, err = globArtifacts(root, criterion.ArtifactGlob)
		if err != nil {
			return ev, err
		}
		if len(matches) == 0 {
			ev.Status = workflow.CriterionStatusFailed
			ev.Summary = "artifact not found: " + criterion.ArtifactGlob
			return ev, nil
		}
	}
	var reasons []string
	for _, rel := range matches {
		status, detail, err := checkArtifactFile(root, rel, criterion.MinBytes, criterion.ExpectedSHA256)
		if err != nil {
			return ev, err
		}
		if status == workflow.CriterionStatusPassed {
			ev.Status = workflow.CriterionStatusPassed
			ev.Summary = detail
			ref, saveErr := evidence.SaveCriterionEvidence(eval.Root, evidence.CriterionEvidenceRecord{
				Kind:         workflow.CriterionKindArtifact,
				CriterionID:  criterion.ID,
				CandidateSHA: eval.CandidateSHA,
				SpecVersion:  eval.SpecVersion,
				SpecSHA256:   eval.SpecSHA256,
				Status:       workflow.CriterionStatusPassed,
				Summary:      detail,
				CheckedAt:    ev.CheckedAt,
			})
			if saveErr != nil {
				return ev, fmt.Errorf("criterion %q: save artifact evidence: %w", criterion.ID, saveErr)
			}
			ev.EvidenceRef = ref
			return ev, nil
		}
		reasons = append(reasons, detail)
	}
	sort.Strings(reasons)
	ev.Status = workflow.CriterionStatusFailed
	ev.Summary = strings.Join(reasons, "; ")
	if len(ev.Summary) > 500 {
		ev.Summary = ev.Summary[:500] + "…"
	}
	return ev, nil
}
