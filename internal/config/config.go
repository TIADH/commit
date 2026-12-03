package config

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

type Config struct {
	CurrentProvider    string              `toml:"current_provider"`
	CurrentModel       string              `toml:"current_model"`
	CustomSystemPrompt string              `toml:"custom_system_prompt"`
	Providers          map[string]Provider `toml:"providers"`
	Models             []Model             `toml:"models"`
}

type Provider struct {
	URL       string `toml:"url"`
	APIKeyEnv string `toml:"api_key_env"`
	APIKey    string `toml:"-"`
}

type Model struct {
	Name            string `toml:"name"`
	Provider        string `toml:"provider"`
	MaxInputTokens  int    `toml:"max_input_tokens"`
	MaxOutputTokens int    `toml:"max_output_tokens"`
}

func Dir() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "commit"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("get home dir: %w", err)
	}
	return filepath.Join(home, ".config", "commit"), nil
}

func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.toml"), nil
}

func EnvPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, ".env"), nil
}

func Load() (*Config, error) {
	path, err := Path()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	var cfg Config
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	if err := cfg.loadEnv(); err != nil {
		return nil, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c *Config) loadEnv() error {
	envPath, err := EnvPath()
	if err != nil {
		return err
	}
	env, err := readEnvFile(envPath)
	if err != nil {
		if os.IsNotExist(err) {
			env = map[string]string{}
		} else {
			return fmt.Errorf("read env %s: %w", envPath, err)
		}
	}
	// also check process env as fallback
	for name, p := range c.Providers {
		keyEnv := p.APIKeyEnv
		if keyEnv == "" {
			keyEnv = defaultAPIKeyEnv(name)
		}
		if v, ok := env[keyEnv]; ok && v != "" {
			p.APIKey = v
		} else if v := os.Getenv(keyEnv); v != "" {
			p.APIKey = v
		}
		c.Providers[name] = p
	}
	return nil
}

func defaultAPIKeyEnv(provider string) string {
	// normalize: openai -> OPENAI_API_KEY, my-provider -> MY_PROVIDER_API_KEY
	s := strings.ToUpper(provider)
	s = strings.ReplaceAll(s, "-", "_")
	s = strings.ReplaceAll(s, ".", "_")
	s = strings.ReplaceAll(s, " ", "_")
	return s + "_API_KEY"
}

func readEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if len(v) >= 2 {
			if (v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'') {
				v = v[1 : len(v)-1]
			}
		}
		out[k] = v
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Config) Validate() error {
	if c.CurrentProvider == "" {
		return fmt.Errorf("config: current_provider is required")
	}
	if c.CurrentModel == "" {
		return fmt.Errorf("config: current_model is required")
	}
	p, ok := c.Providers[c.CurrentProvider]
	if !ok {
		return fmt.Errorf("config: current_provider %q not found in providers", c.CurrentProvider)
	}
	if p.URL == "" {
		return fmt.Errorf("config: provider %q url is required", c.CurrentProvider)
	}
	if p.APIKey == "" {
		envName := p.APIKeyEnv
		if envName == "" {
			envName = defaultAPIKeyEnv(c.CurrentProvider)
		}
		envPath, _ := EnvPath()
		return fmt.Errorf("config: provider %q api key not found (set %s in %s)", c.CurrentProvider, envName, envPath)
	}
	var found bool
	for _, m := range c.Models {
		if m.Name == c.CurrentModel && (m.Provider == "" || m.Provider == c.CurrentProvider) {
			found = true
			if m.MaxInputTokens <= 0 {
				return fmt.Errorf("config: model %q max_input_tokens must be > 0", m.Name)
			}
			if m.MaxOutputTokens <= 0 {
				return fmt.Errorf("config: model %q max_output_tokens must be > 0", m.Name)
			}
			break
		}
	}
	if !found {
		return fmt.Errorf("config: current_model %q not found for provider %q", c.CurrentModel, c.CurrentProvider)
	}
	return nil
}

func (c *Config) CurrentModelConfig() (Model, error) {
	for _, m := range c.Models {
		if m.Name == c.CurrentModel && (m.Provider == "" || m.Provider == c.CurrentProvider) {
			return m, nil
		}
	}
	return Model{}, fmt.Errorf("model %q not found", c.CurrentModel)
}

func (c *Config) CurrentProviderConfig() (Provider, error) {
	p, ok := c.Providers[c.CurrentProvider]
	if !ok {
		return Provider{}, fmt.Errorf("provider %q not found", c.CurrentProvider)
	}
	return p, nil
}

func EnsureConfigDir() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create config dir %s: %w", dir, err)
	}
	return dir, nil
}

// SaveEnvKey writes or updates a key in the .env file and ensures chmod 600.
func SaveEnvKey(key, value string) error {
	dir, err := EnsureConfigDir()
	if err != nil {
		return err
	}
	envPath := filepath.Join(dir, ".env")
	env, err := readEnvFile(envPath)
	if err != nil {
		if os.IsNotExist(err) {
			env = map[string]string{}
		} else {
			return err
		}
	}
	env[key] = value
	if err := writeEnvFile(envPath, env); err != nil {
		return err
	}
	return os.Chmod(envPath, 0o600)
}

func writeEnvFile(path string, env map[string]string) error {
	// deterministic order not critical; simple write
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	for k, v := range env {
		fmt.Fprintf(w, "%s=%s\n", k, quoteEnvValue(v))
	}
	return w.Flush()
}

func quoteEnvValue(v string) string {
	if strings.ContainsAny(v, " \t#\"'\\\n") {
		r := strings.ReplaceAll(v, "\\", "\\\\")
		r = strings.ReplaceAll(r, "\"", "\\\"")
		r = strings.ReplaceAll(r, "\n", "\\n")
		return "\"" + r + "\""
	}
	return v
}

// EnsureEnvPermissions sets .env to 0600 if it exists.
func EnsureEnvPermissions() error {
	envPath, err := EnvPath()
	if err != nil {
		return err
	}
	info, err := os.Stat(envPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Mode().Perm() != 0o600 {
		return os.Chmod(envPath, 0o600)
	}
	return nil
}
