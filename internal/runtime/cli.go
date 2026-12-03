package runtime

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// systemPrompt replaces Claude Code's own, so a call carries only NicheGraph's prompt.
const systemPrompt = "You are the model NicheGraph calls. Answer only with JSON that matches the given schema."

// answerSystemPrompt replaces Claude Code's own system prompt for the answer, as systemPrompt does for JSON calls.
const answerSystemPrompt = "You are the model NicheGraph calls. Answer the question from the threads given, as the " +
	"prompt asks."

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

// Answer implements Runtime. Claude Code is started at once with stream-json input and output, so the process start is
// paid while the threads are read: the measure of 2026-12-02 gave 1.6 to 2.6 s to the first words when the process
// was started before the prompt was ready, and 2.8 to 3.6 s otherwise (.tmp/sources/warm.py; research note "A first
// answer in seconds"). It gets the prompt as one user message and gives the text deltas of its partial messages to
// onText. The flags that leave the person's settings, MCP servers, skills and tools out are those of Run.
func (c ClaudeCode) Answer(ctx context.Context, prompt func() (string, error), onText func(string)) (string, error) {
	path, err := executable(c.Path)
	if err != nil {
		return "", err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := exec.CommandContext(ctx, path, //nolint:gosec // The executable is the Runtime the person chose.
		"-p",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--verbose",
		"--include-partial-messages",
		"--system-prompt", answerSystemPrompt,
		"--strict-mcp-config",
		"--disable-slash-commands",
		"--setting-sources", "",
		"--no-session-persistence",
		"--tools", "",
	)
	HideConsole(cmd)
	cmd.Dir = os.TempDir()

	var stderr bytes.Buffer

	cmd.Stderr = &stderr

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", fmt.Errorf("opening claude's input: %w", err)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", fmt.Errorf("opening claude's output: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("starting claude: %w", err)
	}

	text, answerErr := streamAnswer(stdin, stdout, prompt, onText)

	// With its input closed Claude Code ends; after a failure it is stopped instead.
	_ = stdin.Close()

	if answerErr != nil {
		cancel()
	}

	waitErr := cmd.Wait()

	if answerErr != nil {
		return "", answerErr
	}

	if waitErr != nil && text == "" {
		return "", fmt.Errorf("running claude: %w: %s", waitErr, lastOf(stderr.String()))
	}

	return text, nil
}

// streamAnswer sends the prompt once it is ready and reads Claude Code's stream until its result.
func streamAnswer(stdin io.Writer, stdout io.Reader, prompt func() (string, error), onText func(string)) (string,
	error,
) {
	p, err := prompt()
	if err != nil {
		return "", err
	}

	message, err := json.Marshal(map[string]any{
		"type": "user", "message": map[string]any{"role": "user", "content": p},
	})
	if err != nil {
		return "", fmt.Errorf("encoding the prompt: %w", err)
	}

	if _, err := stdin.Write(append(message, '\n')); err != nil {
		return "", fmt.Errorf("sending the prompt to claude: %w", err)
	}

	var text strings.Builder

	lines := bufio.NewScanner(stdout)
	lines.Buffer(make([]byte, 0, 64<<10), maxStreamLine)

	for lines.Scan() {
		var event struct {
			Type  string `json:"type"`
			Event struct {
				Type  string `json:"type"`
				Delta struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"delta"`
			} `json:"event"`
			IsError bool   `json:"is_error"`
			Subtype string `json:"subtype"`
			Result  string `json:"result"`
		}

		if json.Unmarshal(lines.Bytes(), &event) != nil {
			continue // a line that is not an event, such as a warning
		}

		switch {
		case event.Type == "stream_event" && event.Event.Type == "content_block_delta" &&
			event.Event.Delta.Type == "text_delta":
			text.WriteString(event.Event.Delta.Text)
			onText(event.Event.Delta.Text)
		case event.Type == "result" && event.IsError:
			return "", fmt.Errorf("claude answered with an error (%s): %s", event.Subtype, event.Result)
		case event.Type == "result":
			if text.Len() == 0 && event.Result != "" {
				text.WriteString(event.Result)
				onText(event.Result)
			}

			return text.String(), nil
		}
	}

	if err := lines.Err(); err != nil {
		return "", fmt.Errorf("reading claude's answer: %w", err)
	}

	return "", fmt.Errorf("%w: claude stopped before its result", ErrInvalidAnswer)
}

// maxStreamLine caps one line of Claude Code's stream; the result line repeats the whole answer.
const maxStreamLine = 4 << 20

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

// Answer implements Runtime: Codex answers in one piece.
func (c Codex) Answer(ctx context.Context, prompt func() (string, error), onText func(string)) (string, error) {
	return answerWhole(ctx, c, prompt, onText)
}

// executable makes a relative path with a separator absolute: exec resolves it against cmd.Dir (os/exec, Cmd.Path),
// so ./bin/codex would be looked for in the CLI's folder. A bare name such as codex is still looked up in PATH.
func executable(path string) (string, error) {
	if strings.ContainsAny(path, `/\`) && !filepath.IsAbs(path) {
		abs, err := filepath.Abs(path)
		if err != nil {
			return "", fmt.Errorf("resolving %s: %w", path, err)
		}

		return abs, nil
	}

	return path, nil
}

// lastOf keeps the end of a CLI's error output, at most maxStderr bytes.
func lastOf(stderr string) string {
	msg := strings.TrimSpace(stderr)
	if len(msg) > maxStderr {
		msg = msg[len(msg)-maxStderr:]
	}

	return msg
}

// runCLI runs an agent CLI with the prompt on stdin, in dir, and returns what it printed on stdout, also when it fails.
func runCLI(ctx context.Context, path string, args []string, prompt, dir string) ([]byte, error) {
	path, err := executable(path)
	if err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(ctx, path, args...) //nolint:gosec // The executable is the Runtime the person chose.
	HideConsole(cmd)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(prompt)

	var stdout, stderr bytes.Buffer

	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return stdout.Bytes(), fmt.Errorf("running %s: %w: %s", filepath.Base(path), err, lastOf(stderr.String()))
	}

	return stdout.Bytes(), nil
}
