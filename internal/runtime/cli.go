package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// systemPrompt replaces Claude Code's own, so a call carries only NicheGraph's prompt.
const systemPrompt = "You are the model NicheGraph calls. Answer only with JSON that matches the given schema."

// maxStderr caps how much of a CLI's error output goes into an error message.
const maxStderr = 2000

// retriesExhausted is the result subtype Claude Code gives when no answer matched the schema after its own retries
// (Agent SDK, "Structured outputs": error_max_structured_output_retries).
const retriesExhausted = "error_max_structured_output_retries"

// ClaudeCode calls `claude -p` on the subscription logged in on the machine (issue #1, Runtime). The prompt goes in on
// stdin and the answer comes back in the result's structured_output, checked by hand on 2026-11-29 with Claude Code
// 2.1.332. The person's own settings, CLAUDE.md files, MCP servers and skills are left out: with them a one-line
// question cost 0.26 USD in the CLI's accounting, without them 0.011 USD.
type ClaudeCode struct {
	// Path is the claude executable.
	Path string
}

// Name implements Runtime.
func (ClaudeCode) Name() string { return "claude-code" }

// Run implements Runtime.
func (c ClaudeCode) Run(ctx context.Context, prompt string, schema []byte) ([]byte, error) {
	var compact bytes.Buffer
	if err := json.Compact(&compact, schema); err != nil {
		return nil, fmt.Errorf("compacting the schema: %w", err)
	}

	args := []string{
		"-p",
		"--output-format", "json",
		"--json-schema", compact.String(),
		"--system-prompt", systemPrompt,
		"--strict-mcp-config",
		"--disable-slash-commands",
		"--setting-sources", "",
		"--no-session-persistence",
		"--tools", "",
	}

	out, runErr := runCLI(ctx, c.Path, args, prompt, os.TempDir())

	var result struct {
		IsError          bool            `json:"is_error"`
		Subtype          string          `json:"subtype"`
		Result           string          `json:"result"`
		StructuredOutput json.RawMessage `json:"structured_output"`
	}

	// claude may exit non-zero after printing an error result, so the result is read before the exit status.
	if err := json.Unmarshal(out, &result); err != nil {
		if runErr != nil {
			return nil, runErr
		}

		return nil, fmt.Errorf("%w: claude printed no JSON result: %w", ErrInvalidAnswer, err)
	}

	if result.IsError || runErr != nil {
		err := fmt.Errorf("claude answered with an error (%s): %s", result.Subtype, result.Result)
		if result.Subtype == retriesExhausted {
			return nil, fmt.Errorf("%w: %w", ErrInvalidAnswer, err)
		}

		return nil, errors.Join(err, runErr)
	}

	if len(result.StructuredOutput) == 0 || string(result.StructuredOutput) == "null" {
		return nil, fmt.Errorf("%w: claude returned no structured output", ErrInvalidAnswer)
	}

	return result.StructuredOutput, nil
}

// Codex calls `codex exec` on the ChatGPT plan logged in on the machine. OpenAI documents this use: "If you use Codex
// through Codex CLI ... you can also control it programmatically", including to "Integrate Codex within your own
// application", and --output-schema "for automated workflows" (docs/research/2026-11-29-codex-from-a-program.md).
// Checked by hand on 2026-11-29 with codex-cli 0.172.0.
type Codex struct {
	// Path is the codex executable.
	Path string
}

// Name implements Runtime.
func (Codex) Name() string { return "codex" }

// codexFeaturesOff are the Codex features that give the model a tool, from `codex features list` (codex-cli 0.172.0).
// Forum text is in the prompt, so a post could ask Codex to read a file, open a URL or act in the ChatGPT apps of the
// person's account; with these off Codex listed no tool that reaches the machine, the web or the account (issue #43).
var codexFeaturesOff = []string{
	"shell_tool", "unified_exec", "code_mode_host",
	"apps", "plugins", "remote_plugin",
	"image_generation", "view_image", "goals",
	"multi_agent", "multi_agent_v2",
	"browser_use", "browser_use_external", "computer_use",
	"in_app_browser", "in_app_chat", "in_app_local_automation",
	"sleep_tool", "skill_search", "tool_suggest", "hooks",
	"workspace_dependencies", "worktrees", "mentions_v2", "default_mode_request_user_input",
}

// Run implements Runtime. Codex reads the schema from a file and writes its last message to another, both in a
// temporary folder that is also its working folder, so no project's AGENTS.md is read; its sandbox is read-only, web
// search is off and so is every feature in codexFeaturesOff. Reasoning effort is high: at the model's default the
// model often answered with no reasoning, and those answers were mostly an empty graph (issue #45).
func (c Codex) Run(ctx context.Context, prompt string, schema []byte) ([]byte, error) {
	dir, err := os.MkdirTemp("", "nichegraph-codex-")
	if err != nil {
		return nil, fmt.Errorf("making a folder for codex: %w", err)
	}

	defer func() { _ = os.RemoveAll(dir) }()

	schemaFile := filepath.Join(dir, "schema.json")
	if err := os.WriteFile(schemaFile, schema, 0o600); err != nil {
		return nil, fmt.Errorf("writing the schema: %w", err)
	}

	lastMessage := filepath.Join(dir, "answer.json")

	args := []string{
		"exec",
		"--output-schema", schemaFile,
		"--output-last-message", lastMessage,
		"--skip-git-repo-check",
		"--ephemeral",
		"--ignore-user-config",
		"--ignore-rules",
		"--sandbox", "read-only",
		"-c", "project_doc_max_bytes=0",
		"-c", `web_search="disabled"`,
		"-c", `model_reasoning_effort="high"`,
	}

	// -c rather than --disable: --disable fails the call on a feature this version does not know, -c ignores it, so a
	// feature OpenAI removes later does not stop every Run.
	for _, f := range codexFeaturesOff {
		args = append(args, "-c", "features."+f+"=false")
	}

	args = append(args, "--cd", dir, "-")

	if _, err := runCLI(ctx, c.Path, args, prompt, dir); err != nil {
		return nil, err
	}

	answer, err := os.ReadFile(lastMessage) //nolint:gosec // The path is in a folder this function just made.
	if err != nil {
		return nil, fmt.Errorf("%w: codex wrote no answer: %w", ErrInvalidAnswer, err)
	}

	return bytes.TrimSpace(answer), nil
}

// runCLI runs an agent CLI with the prompt on stdin, in dir, and returns what it printed on stdout, also when it fails.
func runCLI(ctx context.Context, path string, args []string, prompt, dir string) ([]byte, error) {
	// exec resolves a relative path with a separator against cmd.Dir (os/exec, Cmd.Path), so ./bin/codex is made
	// absolute first; a bare name such as codex is still looked up in PATH.
	if strings.ContainsAny(path, `/\`) && !filepath.IsAbs(path) {
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, fmt.Errorf("resolving %s: %w", path, err)
		}

		path = abs
	}

	cmd := exec.CommandContext(ctx, path, args...) //nolint:gosec // The executable is the Runtime the person chose.
	HideConsole(cmd)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(prompt)

	var stdout, stderr bytes.Buffer

	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > maxStderr {
			msg = msg[len(msg)-maxStderr:]
		}

		return stdout.Bytes(), fmt.Errorf("running %s: %w: %s", filepath.Base(path), err, msg)
	}

	return stdout.Bytes(), nil
}
