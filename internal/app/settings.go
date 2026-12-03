package app

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/AnhTuan2111/nichegraph/internal/runtime"
	"github.com/AnhTuan2111/nichegraph/internal/store/db"
)

// Settings are what the Settings screen changes.
type Settings struct {
	// Runtime is "claude-code", "codex" or "gemini-api"; the Gemini API needs a saved key.
	Runtime string `json:"runtime"`
	// Language is the interface's language, "vi" or "en".
	Language string `json:"language"`
}

// defaults are the settings before the person changes any.
var defaults = Settings{Runtime: "claude-code", Language: "vi"}

// Settings returns the settings, the defaults where none was saved.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	rows, err := s.store.ListSettings(ctx)
	if err != nil {
		return Settings{}, fmt.Errorf("reading settings: %w", err)
	}

	out := defaults

	for _, r := range rows {
		switch r.Key {
		case "runtime":
			out.Runtime = r.Value
		case "language":
			out.Language = r.Value
		}
	}

	return out, nil
}

// SaveSettings saves the settings after checking each value.
func (s *Service) SaveSettings(ctx context.Context, in Settings) error {
	if _, err := NewRuntime(in.Runtime, s.runs.keys); err != nil {
		return err
	}

	if in.Language != "vi" && in.Language != "en" {
		return fmt.Errorf("language %q is not available", in.Language)
	}

	err := s.store.Tx(ctx, func(q *db.Queries) error {
		for key, value := range map[string]string{"runtime": in.Runtime, "language": in.Language} {
			if err := q.SetSetting(ctx, db.SetSettingParams{Key: key, Value: value}); err != nil {
				return fmt.Errorf("saving %s: %w", key, err)
			}
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("saving settings: %w", err)
	}

	return nil
}

// Tool is one agent CLI as the first start screen shows it.
type Tool struct {
	Found   bool   `json:"found"`
	Path    string `json:"path"`
	Version string `json:"version"`
}

// Setup is which agent CLIs the machine has and whether a Gemini API key is saved. Whether a CLI is signed in is
// learned on its first call, since checking beforehand would cost a model call each time the app opens (issue #6).
type Setup struct {
	ClaudeCode Tool      `json:"claudeCode"`
	Codex      Tool      `json:"codex"`
	Gemini     GeminiKey `json:"gemini"`
}

// GeminiKey is the state of the Gemini API block (Figma 06, 06b, 06c): whether a key is saved and its last four
// characters, the only part the window shows; Refused says Google did not accept the key just pasted.
type GeminiKey struct {
	Saved   bool   `json:"saved"`
	Last4   string `json:"last4"`
	Refused bool   `json:"refused"`
}

// Setup finds Claude Code and Codex and reads whether a Gemini API key is saved.
func (s *Service) Setup(ctx context.Context) Setup {
	out := s.setup(ctx)
	out.Gemini = s.geminiKey()

	return out
}

func (s *Service) geminiKey() GeminiKey {
	key, err := s.runs.keys.Get(GeminiKeyName)
	if err != nil || key == "" {
		return GeminiKey{}
	}

	return GeminiKey{Saved: true, Last4: last4(key)}
}

func last4(key string) string {
	r := []rune(key)

	return string(r[max(0, len(r)-4):])
}

// SaveGeminiKey checks the key with Google and keeps it in the system keyring when Google accepts it, as gh checks a
// pasted token before storing it (issue #4, "The key"). A refused key is not kept and comes back as Refused; any other
// failure, such as no keyring on the machine, is an error.
func (s *Service) SaveGeminiKey(ctx context.Context, key string) (GeminiKey, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return GeminiKey{}, errors.New("the key is empty")
	}

	if err := s.checkGeminiKey(ctx, key); err != nil {
		if errors.Is(err, runtime.ErrKeyRefused) {
			return GeminiKey{Refused: true}, nil
		}

		return GeminiKey{}, fmt.Errorf("checking the key: %w", err)
	}

	if err := s.runs.keys.Set(GeminiKeyName, key); err != nil {
		return GeminiKey{}, fmt.Errorf("saving the key: %w", err)
	}

	return GeminiKey{Saved: true, Last4: last4(key)}, nil
}

// DeleteGeminiKey removes the key from the keyring. A Run asked of the Gemini API afterwards fails with ErrNoGeminiKey.
func (s *Service) DeleteGeminiKey() error {
	if err := s.runs.keys.Delete(GeminiKeyName); err != nil {
		return fmt.Errorf("deleting the key: %w", err)
	}

	return nil
}

// versionTimeout bounds `<cli> --version`, which some CLIs answer slowly on their first run.
const versionTimeout = 10 * time.Second

func findTools(ctx context.Context) Setup {
	return Setup{ClaudeCode: findTool(ctx, "claude"), Codex: findTool(ctx, "codex")}
}

func findTool(ctx context.Context, name string) Tool {
	path, err := exec.LookPath(name)
	if err != nil {
		return Tool{}
	}

	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, path, "--version") //nolint:gosec // A CLI found in PATH by name.
	runtime.HideConsole(cmd)

	out, err := cmd.Output()
	if err != nil {
		return Tool{Found: true, Path: path}
	}

	return Tool{Found: true, Path: path, Version: strings.TrimSpace(string(out))}
}
