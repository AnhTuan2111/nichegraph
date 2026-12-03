// Package runtime reaches the model (issue #4). A Runtime turns a prompt and a JSON schema into JSON; Go validates the
// answer against the schema before anything uses it. The model is called twice in a Run, to plan the search and to
// extract the graph (issue #1, "A Run"), each with a prompt compiled into the binary, as hypomnema compiles its skills
// (internal/controlplane/clientcli/skills.go at 1de3b40). The word follows docs/glossary.md.
package runtime

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/AnhTuan2111/nichegraph/internal/nodetype"
)

// Runtime is one way to reach the model: an agent CLI on the person's subscription, or an API key.
type Runtime interface {
	// Name is the Runtime's name as the runs table stores it: "claude-code", "codex" or "gemini-api".
	Name() string
	// Run sends the prompt and returns the model's JSON answer, which it asks to match schema.
	Run(ctx context.Context, prompt string, schema []byte) ([]byte, error)
	// Answer writes a plain-text answer (issue #52). It may start its process before the prompt is ready: prompt
	// blocks until the threads are read, and its error ends the call. onText gets the answer piece by piece as the
	// model writes it, or whole when the Runtime does not stream; the whole text is returned.
	Answer(ctx context.Context, prompt func() (string, error), onText func(string)) (string, error)
}

// ErrInvalidAnswer is returned when the model's answer is not JSON that matches the schema (screen 08 in Figma).
var ErrInvalidAnswer = errors.New("the model's answer does not match the schema")

//go:embed prompts/*
var prompts embed.FS

// PlanResult is what to search: keywords matched against Voz thread titles (issue #49).
type PlanResult struct {
	Queries []string `json:"queries"`
}

// Plan asks the model which keywords cover the question.
func Plan(ctx context.Context, rt Runtime, question string) (PlanResult, error) {
	prompt, err := fill("plan.md", map[string]string{"{{QUESTION}}": question})
	if err != nil {
		return PlanResult{}, err
	}

	var result PlanResult
	if err := ask(ctx, rt, prompt, "plan.schema.json", &result); err != nil {
		return PlanResult{}, fmt.Errorf("planning the search: %w", err)
	}

	return result, nil
}

// PostInput is one post or comment as the model reads it.
type PostInput struct {
	ID       string `json:"id"`
	ParentID string `json:"parent_id,omitempty"`
	Author   string `json:"author"`
	Text     string `json:"text"`
}

// EntityInput is an Entity the Topic already has, so the model reuses its name and type.
type EntityInput struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// ExtractInput is one batch of new Posts with what the Topic already holds.
type ExtractInput struct {
	Question string
	Entities []EntityInput
	Posts    []PostInput
}

// ExtractResult is the graph the model took from one batch (GraphRAG extract_graph and extract_covariates). Every item
// names the Posts it rests on; the Run drops an item that names a Post not in the batch (issue #1, step 4).
type ExtractResult struct {
	Entities []struct {
		Name        string   `json:"name"`
		Type        string   `json:"type"`
		Description string   `json:"description"`
		PostIDs     []string `json:"post_ids"`
	} `json:"entities"`
	Relationships []struct {
		Source      string   `json:"source"`
		Target      string   `json:"target"`
		Description string   `json:"description"`
		PostIDs     []string `json:"post_ids"`
	} `json:"relationships"`
	Claims []struct {
		Entity  string   `json:"entity"`
		Text    string   `json:"text"`
		PostIDs []string `json:"post_ids"`
	} `json:"claims"`
}

// Extract asks the model for the Entities, Relationships and Claims in one batch of Posts.
func Extract(ctx context.Context, rt Runtime, in ExtractInput) (ExtractResult, error) {
	entities, err := json.Marshal(nonNil(in.Entities))
	if err != nil {
		return ExtractResult{}, fmt.Errorf("encoding the entities: %w", err)
	}

	posts, err := json.Marshal(nonNil(in.Posts))
	if err != nil {
		return ExtractResult{}, fmt.Errorf("encoding the posts: %w", err)
	}

	prompt, err := fill("extract.md", map[string]string{
		"{{TYPES}}":    nodetype.Prompt(),
		"{{QUESTION}}": in.Question,
		"{{ENTITIES}}": string(entities),
		"{{POSTS}}":    string(posts),
	})
	if err != nil {
		return ExtractResult{}, err
	}

	var result ExtractResult
	if err := ask(ctx, rt, prompt, "extract.schema.json", &result); err != nil {
		return ExtractResult{}, fmt.Errorf("extracting the graph: %w", err)
	}

	return result, nil
}

// ask runs the prompt, validates the answer against the schema and decodes it into out.
func ask(ctx context.Context, rt Runtime, prompt, schemaFile string, out any) error {
	schema, err := prompts.ReadFile("prompts/" + schemaFile)
	if err != nil {
		return fmt.Errorf("reading %s: %w", schemaFile, err)
	}

	answer, err := rt.Run(ctx, prompt, schema)
	if err != nil {
		return fmt.Errorf("calling %s: %w", rt.Name(), err)
	}

	if err := validate(schemaFile, schema, answer); err != nil {
		return err
	}

	if err := json.Unmarshal(answer, out); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidAnswer, err)
	}

	return nil
}

func validate(name string, schema, answer []byte) error {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema))
	if err != nil {
		return fmt.Errorf("reading the schema %s: %w", name, err)
	}

	c := jsonschema.NewCompiler()
	if err := c.AddResource(name, doc); err != nil {
		return fmt.Errorf("loading the schema %s: %w", name, err)
	}

	compiled, err := c.Compile(name)
	if err != nil {
		return fmt.Errorf("compiling the schema %s: %w", name, err)
	}

	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(answer))
	if err != nil {
		return fmt.Errorf("%w: not JSON: %w", ErrInvalidAnswer, err)
	}

	if err := compiled.Validate(value); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidAnswer, err)
	}

	return nil
}

// fill reads a prompt and replaces its placeholders.
func fill(file string, values map[string]string) (string, error) {
	b, err := prompts.ReadFile("prompts/" + file)
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", file, err)
	}

	pairs := make([]string, 0, 2*len(values))
	for k, v := range values {
		pairs = append(pairs, k, v)
	}

	return strings.NewReplacer(pairs...).Replace(string(b)), nil
}

// nonNil makes a nil slice encode as [] rather than null, so the prompt reads "no entities yet".
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}

	return s
}
