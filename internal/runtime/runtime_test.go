package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fake is the Runtime the tests use (issue #4): it returns a fixed answer and keeps what it was sent.
type fake struct {
	answer string
	prompt string
	schema []byte
}

func (*fake) Name() string { return "fake" }

func (f *fake) Run(_ context.Context, prompt string, schema []byte) ([]byte, error) {
	f.prompt, f.schema = prompt, schema

	return []byte(f.answer), nil
}

func TestPlanSendsTheQuestionAndReadsTheAnswer(t *testing.T) {
	t.Parallel()

	rt := &fake{answer: `{"subreddits":["VietNam","vozforums"],"queries":["Tam Đảo","Tam Dao","homestay"]}`}

	plan, err := Plan(t.Context(), rt, "Homestay nào ở Tam Đảo rẻ mà được khen?")
	require.NoError(t, err)
	assert.Equal(t, []string{"VietNam", "vozforums"}, plan.Subreddits)
	assert.Equal(t, []string{"Tam Đảo", "Tam Dao", "homestay"}, plan.Queries)

	assert.Contains(t, rt.prompt, "Homestay nào ở Tam Đảo rẻ mà được khen?")
	assert.NotContains(t, rt.prompt, "{{", "every placeholder is filled")
	assert.Contains(t, string(rt.schema), `"subreddits"`)
}

// An answer that breaks the schema is refused before anything uses it.
func TestPlanRefusesAnAnswerOutsideTheSchema(t *testing.T) {
	t.Parallel()

	for name, answer := range map[string]string{
		"not JSON":         `Sure! Here are the subreddits: VietNam`,
		"missing queries":  `{"subreddits":["VietNam"]}`,
		"r/ prefix":        `{"subreddits":["r/VietNam"],"queries":["Tam Dao"]}`,
		"extra field":      `{"subreddits":["VietNam"],"queries":["Tam Dao"],"note":"hi"}`,
		"empty subreddits": `{"subreddits":[],"queries":["Tam Dao"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := Plan(t.Context(), &fake{answer: answer}, "Homestay Tam Đảo?")
			require.ErrorIs(t, err, ErrInvalidAnswer)
		})
	}
}

func TestExtractSendsPostsAndEntitiesAndReadsTheGraph(t *testing.T) {
	t.Parallel()

	rt := &fake{answer: `{
	  "entities": [{"name": "Mây Homestay", "type": "homestay", "description": "A homestay in Tam Đảo",
	    "post_ids": ["t3_a"]}],
	  "relationships": [{"source": "Mây Homestay", "target": "Tam Đảo", "description": "lies in",
	    "post_ids": ["t3_a"]}],
	  "claims": [{"entity": "Mây Homestay", "text": "phòng sạch", "post_ids": ["t3_a", "t1_b"]}]
	}`}

	result, err := Extract(t.Context(), rt, ExtractInput{
		Question: "Homestay nào ở Tam Đảo?",
		Entities: []EntityInput{{Name: "Tam Đảo", Type: "place"}},
		Posts: []PostInput{
			{ID: "t3_a", Author: "author1", Text: "Mây Homestay ở Tam Đảo phòng sạch"},
			{ID: "t1_b", ParentID: "t3_a", Author: "author2", Text: "Đồng ý, sạch lắm"},
		},
	})
	require.NoError(t, err)

	require.Len(t, result.Claims, 1)
	assert.Equal(t, []string{"t3_a", "t1_b"}, result.Claims[0].PostIDs)
	assert.Equal(t, "homestay", result.Entities[0].Type)
	assert.Contains(t, rt.prompt, "- homestay: homestays, guesthouses")

	assert.Contains(t, rt.prompt, `"id":"t1_b","parent_id":"t3_a"`)
	assert.Contains(t, rt.prompt, `{"name":"Tam Đảo","type":"place"}`)
	assert.NotContains(t, rt.prompt, "{{")
}

// With no Entities yet the prompt shows an empty list rather than null.
func TestExtractWithNoEntitiesSendsAnEmptyList(t *testing.T) {
	t.Parallel()

	rt := &fake{answer: `{"entities":[],"relationships":[],"claims":[]}`}

	_, err := Extract(t.Context(), rt, ExtractInput{Question: "q", Posts: []PostInput{{ID: "t3_a", Text: "x"}}})
	require.NoError(t, err)
	assert.Contains(t, rt.prompt, "Existing entities (name and type), as JSON:\n\n[]")
}

// A claim must rest on at least one Post.
func TestExtractRefusesAClaimWithoutPosts(t *testing.T) {
	t.Parallel()

	rt := &fake{answer: `{"entities":[],"relationships":[],
	  "claims":[{"entity":"Mây Homestay","text":"rẻ","post_ids":[]}]}`}

	_, err := Extract(t.Context(), rt, ExtractInput{Question: "q"})
	require.ErrorIs(t, err, ErrInvalidAnswer)
}

// The CLIs are replaced by this test binary itself, the helper-process pattern of the standard library's os/exec
// tests: run with NICHEGRAPH_FAKE_CLI set, it records its arguments and stdin, then prints what a real CLI would.
func TestMain(m *testing.M) {
	if mode := os.Getenv("NICHEGRAPH_FAKE_CLI"); mode != "" {
		os.Exit(fakeCLI(mode))
	}

	os.Exit(m.Run())
}

func fakeCLI(mode string) int {
	stdin, _ := io.ReadAll(os.Stdin)
	record, err := json.Marshal(recorded{Args: os.Args[1:], Stdin: string(stdin)})
	if err != nil {
		return 2
	}

	_ = os.WriteFile(os.Getenv("NICHEGRAPH_FAKE_RECORD"), record, 0o600)

	switch mode {
	case "claude":
		fmt.Print(`{"type":"result","subtype":"success","is_error":false,"result":"{\"subreddits\":[\"VietNam\"],` +
			`\"queries\":[\"Tam Dao\"]}","structured_output":{"subreddits":["VietNam"],"queries":["Tam Dao"]}}`)
	case "claude-error":
		fmt.Print(`{"type":"result","subtype":"error_during_execution","is_error":true,"result":"limit reached"}`)
	case "claude-retries":
		fmt.Print(`{"type":"result","subtype":"error_max_structured_output_retries","is_error":true,"result":""}`)

		return 1
	case "codex":
		args := os.Args[1:]
		out := args[slices.Index(args, "--output-last-message")+1]
		_ = os.WriteFile(out, []byte(`{"subreddits":["VietNam"],"queries":["Tam Dao"]}`+"\n"), 0o600)
	case "fail":
		fmt.Fprint(os.Stderr, "Not logged in")

		return 1
	}

	return 0
}

type recorded struct {
	Args  []string `json:"args"`
	Stdin string   `json:"stdin"`
}

// useFakeCLI makes the next CLI call run this test binary in mode, and returns where it records its call.
func useFakeCLI(t *testing.T, mode string) string {
	t.Helper()

	record := filepath.Join(t.TempDir(), "record.json")
	t.Setenv("NICHEGRAPH_FAKE_CLI", mode)
	t.Setenv("NICHEGRAPH_FAKE_RECORD", record)

	return record
}

func readRecord(t *testing.T, path string) recorded {
	t.Helper()

	b, err := os.ReadFile(path)
	require.NoError(t, err)

	var r recorded
	require.NoError(t, json.Unmarshal(b, &r))

	return r
}

// Claude Code gets the prompt on stdin, the schema inline, and none of the person's own context.
func TestClaudeCodeCallsClaudePrint(t *testing.T) { //nolint:paralleltest // t.Setenv cannot run in parallel.
	record := useFakeCLI(t, "claude")

	plan, err := Plan(t.Context(), ClaudeCode{Path: os.Args[0]}, "Homestay Tam Đảo?")
	require.NoError(t, err)
	assert.Equal(t, []string{"Tam Dao"}, plan.Queries)

	r := readRecord(t, record)
	assert.Contains(t, r.Stdin, "Homestay Tam Đảo?")

	for _, flag := range []string{
		"-p", "--strict-mcp-config", "--disable-slash-commands", "--no-session-persistence",
	} {
		assert.Contains(t, r.Args, flag)
	}

	assert.Equal(t, "json", after(r.Args, "--output-format"))
	assert.Empty(t, after(r.Args, "--setting-sources"))
	assert.Empty(t, after(r.Args, "--tools"))
	assert.True(t, json.Valid([]byte(after(r.Args, "--json-schema"))))
	assert.NotContains(t, after(r.Args, "--json-schema"), "\n", "the schema is sent compact")
}

func TestClaudeCodeReportsItsError(t *testing.T) { //nolint:paralleltest // t.Setenv cannot run in parallel.
	useFakeCLI(t, "claude-error")

	_, err := Plan(t.Context(), ClaudeCode{Path: os.Args[0]}, "q")
	require.ErrorContains(t, err, "limit reached")
}

// When Claude Code gives up on matching the schema, the answer is invalid, not a failure to run.
func TestClaudeCodeOutOfRetriesIsInvalid(t *testing.T) { //nolint:paralleltest // t.Setenv cannot run in parallel.
	useFakeCLI(t, "claude-retries")

	_, err := Plan(t.Context(), ClaudeCode{Path: os.Args[0]}, "q")
	require.ErrorIs(t, err, ErrInvalidAnswer)
	require.ErrorContains(t, err, "error_max_structured_output_retries")
}

// A relative executable path is found from the program's folder, not from the folder the CLI runs in.
func TestRelativeExecutablePathIsResolvedFirst(t *testing.T) { //nolint:paralleltest // t.Setenv cannot run in parallel.
	useFakeCLI(t, "codex")

	t.Chdir(filepath.Dir(os.Args[0]))

	rel := "." + string(filepath.Separator) + filepath.Base(os.Args[0])

	_, err := Plan(t.Context(), Codex{Path: rel}, "q")
	require.NoError(t, err)
}

// Codex gets the schema as a file and writes its answer to another, in a folder of its own.
func TestCodexCallsCodexExec(t *testing.T) { //nolint:paralleltest // t.Setenv cannot run in parallel.
	record := useFakeCLI(t, "codex")

	plan, err := Plan(t.Context(), Codex{Path: os.Args[0]}, "Homestay Tam Đảo?")
	require.NoError(t, err)
	assert.Equal(t, []string{"VietNam"}, plan.Subreddits)

	r := readRecord(t, record)
	assert.Equal(t, "exec", r.Args[0])
	assert.Equal(t, "-", r.Args[len(r.Args)-1], "the prompt is read from stdin")
	assert.Contains(t, r.Stdin, "Homestay Tam Đảo?")
	assert.Equal(t, "read-only", after(r.Args, "--sandbox"))
	assert.Equal(t, "project_doc_max_bytes=0", after(r.Args, "-c"))

	// Every tool is off but the answer (issue #43).
	settings := map[string]bool{}
	for i, a := range r.Args {
		if a == "-c" && i+1 < len(r.Args) {
			settings[r.Args[i+1]] = true
		}
	}

	assert.True(t, settings[`web_search="disabled"`], "web search is off")
	assert.True(t, settings[`model_reasoning_effort="high"`], "the model reasons before it answers (issue #45)")
	for _, f := range codexFeaturesOff {
		assert.True(t, settings["features."+f+"=false"], "feature %s is off", f)
	}

	for _, f := range []string{"shell_tool", "unified_exec", "code_mode_host", "apps", "plugins", "multi_agent_v2"} {
		assert.Contains(t, codexFeaturesOff, f, "the tools that reach the machine, the web or the account stay off")
	}

	assert.NotContains(t, r.Args, "--disable", "--disable fails on a feature this version does not know")
	assert.Equal(t, after(r.Args, "--cd"), filepath.Dir(after(r.Args, "--output-schema")))

	_, err = os.Stat(after(r.Args, "--cd"))
	assert.True(t, os.IsNotExist(err), "the folder is removed afterwards")
}

func TestCLIFailureCarriesItsMessage(t *testing.T) { //nolint:paralleltest // t.Setenv cannot run in parallel.
	useFakeCLI(t, "fail")

	_, err := Plan(t.Context(), Codex{Path: os.Args[0]}, "q")
	require.ErrorContains(t, err, "Not logged in")
	assert.True(t, strings.HasPrefix(err.Error(), "planning the search: calling codex"))
}

// after returns the argument that follows flag.
func after(args []string, flag string) string {
	i := slices.Index(args, flag)
	if i < 0 || i+1 >= len(args) {
		return "<missing>"
	}

	return args[i+1]
}
