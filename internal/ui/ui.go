package ui

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func PromptAction(in io.Reader, out io.Writer) (string, error) {
	reader := bufio.NewReader(in)
	for {
		fmt.Fprint(out, "Commit with this message? [y/n/e]: ")
		line, err := reader.ReadString('\n')
		if err != nil && line == "" {
			if err == io.EOF {
				return "n", nil
			}
			return "", err
		}
		line = strings.TrimSpace(strings.ToLower(line))
		switch line {
		case "y", "yes":
			return "y", nil
		case "n", "no":
			return "n", nil
		case "e", "edit":
			return "e", nil
		default:
			fmt.Fprintln(out, "Please enter y, n, or e.")
		}
	}
}

func EditInEditor(initial string) (string, error) {
	editor := strings.TrimSpace(os.Getenv("EDITOR"))
	if editor == "" {
		editor = strings.TrimSpace(os.Getenv("VISUAL"))
	}
	if editor == "" {
		for _, cand := range []string{"vi", "nano", "notepad"} {
			if _, err := exec.LookPath(cand); err == nil {
				editor = cand
				break
			}
		}
	}
	if editor == "" {
		return "", fmt.Errorf("no $EDITOR set and no fallback editor found (tried vi, nano, notepad)")
	}

	f, err := os.CreateTemp("", "commit-msg-*.txt")
	if err != nil {
		return "", fmt.Errorf("create temp file: %w", err)
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err := f.WriteString(initial); err != nil {
		f.Close()
		return "", fmt.Errorf("write temp file: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("close temp file: %w", err)
	}

	cmd := buildEditorCmd(editor, name)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("editor %q failed: %w", editor, err)
	}

	b, err := os.ReadFile(name)
	if err != nil {
		return "", fmt.Errorf("read edited message: %w", err)
	}
	msg := strings.TrimSpace(string(b))
	if msg == "" {
		return "", fmt.Errorf("edited commit message is empty")
	}
	// Strip comment lines commonly used by git editors? Not necessary, but harmless.
	lines := strings.Split(msg, "\n")
	kept := make([]string, 0, len(lines))
	for _, l := range lines {
		if strings.HasPrefix(l, "#") {
			continue
		}
		kept = append(kept, l)
	}
	msg = strings.TrimSpace(strings.Join(kept, "\n"))
	if msg == "" {
		return "", fmt.Errorf("edited commit message is empty")
	}
	return msg, nil
}

func buildEditorCmd(editor, file string) *exec.Cmd {
	// Support EDITOR values with args, e.g. "code --wait"
	parts := splitCommand(editor)
	parts = append(parts, file)
	if filepath.IsAbs(parts[0]) || !strings.ContainsAny(parts[0], "/\\") {
		return exec.Command(parts[0], parts[1:]...)
	}
	return exec.Command(parts[0], parts[1:]...)
}

func splitCommand(s string) []string {
	var parts []string
	var cur strings.Builder
	inQuote := byte(0)
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if escaped {
			cur.WriteByte(c)
			escaped = false
			continue
		}
		if c == '\\' && inQuote != '\'' {
			escaped = true
			continue
		}
		if inQuote != 0 {
			if c == inQuote {
				inQuote = 0
			} else {
				cur.WriteByte(c)
			}
			continue
		}
		if c == '"' || c == '\'' {
			inQuote = c
			continue
		}
		if c == ' ' || c == '\t' {
			if cur.Len() > 0 {
				parts = append(parts, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteByte(c)
	}
	if cur.Len() > 0 {
		parts = append(parts, cur.String())
	}
	if len(parts) == 0 {
		return []string{s}
	}
	return parts
}
