# commit

`commit` is a small CLI that generates a git commit message for your staged changes using an OpenAI-compatible chat completions API.

## Features

- Generates commit messages from staged diff and file stats
- Uses configurable providers and models from `config.toml`
- Reads API keys from a local `.env` file or process environment
- Excludes common lock/sum files from the prompt by default
- Lets you accept, cancel, or edit the proposed message before committing
- Supports a custom system prompt

## Installation

With Go installed:

```sh
go install github.com/TIADH/commit@latest
```

Or build from source:

```sh
git clone git@github.com:TIADH/commit.git
cd commit
go build -o commit .
```

## Configuration

`commit` reads configuration from:

- `$XDG_CONFIG_HOME/commit/` if `XDG_CONFIG_HOME` is set
- otherwise `~/.config/commit/`

Run `commit init` to create starter files:

```sh
commit init
```

This creates `config.toml` and `.env` in the config directory if they do not already exist. The `.env` file is created with mode `0600`.

### `config.toml`

Example:

```toml
current_provider = "openai"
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
```

Fields:

- `current_provider`: provider name to use
- `current_model`: model name to use
- `custom_system_prompt`: optional system prompt override
- `providers.<name>.url`: base API URL; `/chat/completions` is appended
- `providers.<name>.api_key_env`: optional env var name for the API key
- `models[].name`: model identifier sent to the API
- `models[].provider`: provider this model belongs to
- `models[].max_input_tokens`: used to estimate/truncate diff input
- `models[].max_output_tokens`: sent as `max_tokens`

### `.env`

API keys are loaded from the config directory `.env` file first, then from the process environment.

If `api_key_env` is not set, the default is `<PROVIDER>_API_KEY`, with the provider name uppercased and non-alphanumeric characters replaced by `_`.

Example:

```dotenv
OPENAI_API_KEY=your-api-key
```

## Usage

Stage changes, then run:

```sh
commit
```

Flow:

1. Collect staged files, excluding common lock/sum files.
2. Build a prompt from the staged file list, `git diff --cached --stat`, and `git diff --cached`.
3. Request a completion from the configured OpenAI-compatible endpoint.
4. Show the proposed commit message and prompt for an action.

Prompt actions:

- `y` - commit with the proposed message
- `n` - cancel
- `e` - edit the message in `$EDITOR`/`$VISUAL`, or a fallback editor

### Flags

```text
-v, --verbose   Show verbose request/response error details
-h, --help      Help for commit
```

### Commands

```text
commit init     Generate default config.toml and .env files
```

## Notes

- Only staged changes are considered.
- Common lock and sum files are excluded from the generated prompt, including `go.sum`, `package-lock.json`, `yarn.lock`, `pnpm-lock.yaml`, and files ending in `.lock` or `.sum`.
- Large diffs are truncated to fit the configured `max_input_tokens` budget.
- The tool expects an OpenAI-compatible `POST /chat/completions` endpoint.
