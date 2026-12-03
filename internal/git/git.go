package git

import (
	"bytes"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

var excludedNames = map[string]bool{
	"go.sum":              true,
	"package-lock.json":   true,
	"yarn.lock":           true,
	"pnpm-lock.yaml":      true,
	"composer.lock":       true,
	"Gemfile.lock":        true,
	"Cargo.lock":          true,
	"poetry.lock":         true,
	"Pipfile.lock":        true,
	"pubspec.lock":        true,
	"mix.lock":            true,
	"Podfile.lock":        true,
	"flake.lock":          true,
	"uv.lock":             true,
	"bun.lockb":           true,
	"bun.lock":            true,
	"shrinkwrap.yaml":     true,
	"npm-shrinkwrap.json": true,
}

var excludedSuffixes = []string{
	".sum",
	".lock",
}

func IsExcluded(path string) bool {
	base := filepath.Base(path)
	if excludedNames[base] {
		return true
	}
	lower := strings.ToLower(base)
	for _, suf := range excludedSuffixes {
		if strings.HasSuffix(lower, suf) {
			// already covered common cases, but keep .sum/.lock generic
			return true
		}
	}
	return false
}

func StagedFiles() ([]string, error) {
	out, err := run("git", "diff", "--cached", "--name-only", "--diff-filter=ACMR")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(out) == "" {
		return nil, nil
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	files := make([]string, 0, len(lines))
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if IsExcluded(l) {
			continue
		}
		files = append(files, l)
	}
	sort.Strings(files)
	return files, nil
}

func StagedDiff(files []string) (string, error) {
	if len(files) == 0 {
		return "", nil
	}
	args := append([]string{"diff", "--cached", "--"}, files...)
	return run("git", args...)
}

func StagedStat(files []string) (string, error) {
	if len(files) == 0 {
		return "", nil
	}
	args := append([]string{"diff", "--cached", "--stat", "--"}, files...)
	return run("git", args...)
}

func Commit(message string) error {
	cmd := exec.Command("git", "commit", "-m", message)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = &bytes.Buffer{}
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return fmt.Errorf("git commit: %s", msg)
		}
		return fmt.Errorf("git commit: %w", err)
	}
	return nil
}

func RepoRoot() (string, error) {
	out, err := run("git", "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func run(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), msg)
	}
	return stdout.String(), nil
}
