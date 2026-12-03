package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/TIADH/commit/internal/config"
	"github.com/TIADH/commit/internal/git"
	"github.com/TIADH/commit/internal/llm"
	"github.com/TIADH/commit/internal/ui"
	"github.com/spf13/cobra"
)

const defaultSystemPrompt = `You write git commit messages.

Rules:
- Return only the commit message, with no markdown fences or extra explanation.
- Use a concise imperative subject line.
- Add a short body only when it adds useful context.
- Focus on the intent and effect of the staged changes.
- Do not mention files that were excluded from the diff.`

func main() {
	var verbose bool

	rootCmd := &cobra.Command{
		Use:   "commit",
		Short: "Generate a git commit message for staged changes using an LLM",
		Long: `Generate a git commit message for staged changes using a configured LLM provider.

Flow:
  1. Select staged files (excluding lock/sum files)
  2. Build prompt from default or custom system prompt in config
  3. Request an LLM completion
  4. Prompt for action: y (commit), n (cancel), e (edit in $EDITOR)`,
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(cmd.Context(), verbose)
		},
	}
	rootCmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Show verbose request/response error details")

	rootCmd.AddCommand(initCmd())

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func initCmd() *cobra.Command {
	return &cobra.Command{
		Use:           "init",
		Short:         "Generate default config.toml and .env files",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := config.EnsureConfigDir()
			if err != nil {
				return err
			}
			cfgPath, err := config.Path()
			if err != nil {
				return err
			}
			envPath, err := config.EnvPath()
			if err != nil {
				return err
			}

			cfgCreated, err := writeFileIfMissing(cfgPath, []byte(exampleConfig()), 0o600)
			if err != nil {
				return err
			}
			envCreated, err := writeFileIfMissing(envPath, []byte(exampleEnv()), 0o600)
			if err != nil {
				return err
			}
			// Ensure permissions even if files already existed.
			if err := os.Chmod(envPath, 0o600); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("chmod .env: %w", err)
			}

			fmt.Println("Config directory:", dir)
			if cfgCreated {
				fmt.Println("Created:", cfgPath)
			} else {
				fmt.Println("Exists:", cfgPath)
			}
			if envCreated {
				fmt.Println("Created:", envPath)
			} else {
				fmt.Println("Exists:", envPath)
			}
			fmt.Println("Set your API key in .env and adjust config.toml as needed.")
			return nil
		},
	}
}

func writeFileIfMissing(path string, data []byte, perm os.FileMode) (bool, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		if os.IsExist(err) {
			return false, nil
		}
		return false, err
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return false, err
	}
	return true, nil
}

func exampleEnv() string {
	return "# API keys for configured providers\n# Default env var name is <PROVIDER>_API_KEY (uppercased, non-alnum -> _)\nOPENAI_API_KEY=\n"
}

func run(ctx context.Context, verbose bool) error {
	// Ensure .env permissions if present.
	_ = config.EnsureEnvPermissions()

	cfg, err := config.Load()
	if err != nil {
		cfgPath, _ := config.Path()
		envPath, _ := config.EnvPath()
		return fmt.Errorf("load config: %w\n\nExpected config at %s and API key in %s (chmod 600). Example config.toml:\n\n%s", err, cfgPath, envPath, exampleConfig())
	}

	files, err := git.StagedFiles()
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no staged files to commit (lock/sum files are excluded)")
	}

	stat, err := git.StagedStat(files)
	if err != nil {
		return err
	}
	diff, err := git.StagedDiff(files)
	if err != nil {
		return err
	}

	model, err := cfg.CurrentModelConfig()
	if err != nil {
		return err
	}
	provider, err := cfg.CurrentProviderConfig()
	if err != nil {
		return err
	}

	systemPrompt := strings.TrimSpace(cfg.CustomSystemPrompt)
	if systemPrompt == "" {
		systemPrompt = defaultSystemPrompt
	}

	userPrompt := buildUserPrompt(files, stat, diff, model.MaxInputTokens, systemPrompt)

	client := llm.New(provider.URL, provider.APIKey, model.Name, model.MaxOutputTokens)
	client.Verbose = verbose
	msg, err := client.Complete(ctx, systemPrompt, userPrompt)
	if err != nil {
		return err
	}

	for {
		fmt.Println()
		fmt.Println("Proposed commit message:")
		fmt.Println("────────────────────────")
		fmt.Println(msg)
		fmt.Println("────────────────────────")

		action, err := ui.PromptAction(os.Stdin, os.Stdout)
		if err != nil {
			return err
		}
		switch action {
		case "y":
			if err := git.Commit(msg); err != nil {
				return err
			}
			fmt.Println("Committed.")
			return nil
		case "n":
			fmt.Println("Canceled.")
			return nil
		case "e":
			edited, err := ui.EditInEditor(msg + "\n")
			if err != nil {
				return err
			}
			msg = edited
		default:
			return fmt.Errorf("unexpected action: %s", action)
		}
	}
}

func buildUserPrompt(files []string, stat, diff string, maxInputTokens int, systemPrompt string) string {
	var b strings.Builder
	b.WriteString("Generate a git commit message for the following staged changes.\n\n")
	b.WriteString("Staged files:\n")
	for _, f := range files {
		b.WriteString("- ")
		b.WriteString(f)
		b.WriteString("\n")
	}
	b.WriteString("\nStat:\n")
	b.WriteString(stat)
	b.WriteString("\nDiff:\n")

	prefix := b.String()
	// Rough token estimate: ~4 chars per token. Reserve room for system prompt, output, and overhead.
	reserve := estimateTokens(systemPrompt) + 1024
	if reserve < 2048 {
		reserve = 2048
	}
	available := maxInputTokens - reserve
	if available < 512 {
		available = 512
	}
	maxDiffChars := available * 4
	// also cap to a reasonable absolute size
	if maxDiffChars > 200000 {
		maxDiffChars = 200000
	}

	if len(diff) > maxDiffChars {
		diff = diff[:maxDiffChars] + "\n\n[diff truncated to fit model input limit]\n"
	}
	b.WriteString(diff)
	_ = prefix
	return b.String()
}

func estimateTokens(s string) int {
	if s == "" {
		return 0
	}
	// Rough heuristic: 1 token ~= 4 characters.
	n := len(s) / 4
	if len(s)%4 != 0 {
		n++
	}
	return n
}

func exampleConfig() string {
	return `current_provider = "openai"
current_model = "gpt-4o-mini"
# custom_system_prompt = "Optional custom system prompt"

[providers.openai]
url = "https://api.openai.com/v1"
# api_key_env = "OPENAI_API_KEY" # optional, defaults to <PROVIDER>_API_KEY

[[models]]
name = "gpt-4o-mini"
provider = "openai"
max_input_tokens = 128000
max_output_tokens = 16384
`
}
