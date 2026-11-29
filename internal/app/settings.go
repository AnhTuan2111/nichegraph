package app

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/AnhTuan2111/nichegraph/internal/store/db"
)

// Settings are what the Settings screen changes.
type Settings struct {
	// Runtime is "claude-code" or "codex"; the Gemini API comes with its Runtime (#4).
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
	if _, err := NewRuntime(in.Runtime); err != nil {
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

// Setup is which agent CLIs the machine has. Whether one is signed in is learned on its first call, since checking
// beforehand would cost a model call each time the app opens (issue #6).
type Setup struct {
	ClaudeCode Tool `json:"claudeCode"`
	Codex      Tool `json:"codex"`
}

// Setup finds Claude Code and Codex.
func (s *Service) Setup(ctx context.Context) Setup {
	return s.setup(ctx)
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

	out, err := exec.CommandContext(ctx, path, "--version").Output() //nolint:gosec // A CLI found in PATH by name.
	if err != nil {
		return Tool{Found: true, Path: path}
	}

	return Tool{Found: true, Path: path, Version: strings.TrimSpace(string(out))}
}
