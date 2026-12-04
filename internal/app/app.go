// Package app is what the desktop app's window calls (issue #14, part of #6): each exported method of Service is a
// Wails service method the front end reaches through generated TypeScript bindings, and a Run's progress goes to the
// window through an Emitter. Wails itself stays in cmd/nichegraph, so this package is tested without a window.
package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/AnhTuan2111/nichegraph/internal/keyring"
	"github.com/AnhTuan2111/nichegraph/internal/nodetype"
	"github.com/AnhTuan2111/nichegraph/internal/run"
	"github.com/AnhTuan2111/nichegraph/internal/runtime"
	"github.com/AnhTuan2111/nichegraph/internal/store"
	"github.com/AnhTuan2111/nichegraph/internal/store/db"
)

// RunEvent is the name of the event that carries a Run's progress (run.Event) to the window.
const RunEvent = "run"

// maxTitle caps a Topic's title, taken from its first question, so the sidebar stays readable.
const maxTitle = 120

// ErrRunGoing refuses a question on a Topic that has a Run going.
var ErrRunGoing = run.ErrRunGoing

// Emitter sends an event to the window; cmd/nichegraph gives Wails' Event.Emit.
type Emitter func(name string, data any)

// Runs starts Runs in the background and keeps count of them, so the shell knows whether closing the window may quit.
type Runs struct {
	store      *store.Store
	source     run.Source
	keys       keyring.Keyring
	newRuntime func(name string) (runtime.Runtime, error)
	emit       Emitter
	now        func() time.Time

	// Scorer keeps the posts that help answer the question (issue #58); nil keeps every post.
	Scorer run.Scorer

	// ctx is the app's lifetime: closing the app cancels the Runs going.
	ctx context.Context //nolint:containedctx // The app's lifetime, which every background Run follows.

	mu      sync.Mutex
	going   map[int64]bool
	wg      sync.WaitGroup
	onEmpty func()
}

// NewRuns returns the Runs of the app; ctx ends when the app quits. keys holds the Gemini API key.
func NewRuns(ctx context.Context, st *store.Store, source run.Source, emit Emitter, keys keyring.Keyring) *Runs {
	return &Runs{
		store: st, source: source, keys: keys, emit: emit, now: time.Now, ctx: ctx,
		newRuntime: func(name string) (runtime.Runtime, error) { return NewRuntime(name, keys) },
		going:      map[int64]bool{},
	}
}

// GeminiKeyName is the name the Gemini API key is kept under in the keyring.
const GeminiKeyName = "gemini-api"

// ErrNoGeminiKey refuses the Gemini Runtime while no key is saved.
var ErrNoGeminiKey = errors.New("no Gemini API key is saved")

// NewRuntime returns the Runtime the settings name; the Gemini API takes its key from keys.
func NewRuntime(name string, keys keyring.Keyring) (runtime.Runtime, error) {
	switch name {
	case "claude-code":
		return runtime.ClaudeCode{Path: "claude"}, nil
	case "codex":
		return runtime.Codex{Path: "codex"}, nil
	case "gemini-api":
		key, err := keys.Get(GeminiKeyName)
		if errors.Is(err, keyring.ErrNotFound) {
			return nil, ErrNoGeminiKey
		}

		if err != nil {
			return nil, fmt.Errorf("reading the Gemini API key: %w", err)
		}

		return runtime.Gemini{Key: key}, nil
	default:
		return nil, fmt.Errorf("runtime %q is not available", name)
	}
}

// Recover marks failed the Runs the app was closed on (FailInterruptedRuns), so their Topics can run again. The shell
// calls it once on start.
func (r *Runs) Recover(ctx context.Context) error {
	if _, err := r.store.FailInterruptedRuns(ctx, store.NullInt64(r.now().UnixMilli())); err != nil {
		return fmt.Errorf("marking interrupted runs: %w", err)
	}

	return nil
}

// Going is how many Runs are going.
func (r *Runs) Going() int {
	r.mu.Lock()
	defer r.mu.Unlock()

	return len(r.going)
}

// OnEmpty sets what happens when the last Run going ends; the shell quits then if the window was closed.
func (r *Runs) OnEmpty(f func()) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.onEmpty = f
}

// Wait blocks until every Run started has ended.
func (r *Runs) Wait() {
	r.wg.Wait()
}

// start begins a Run of the question on the Topic in the background.
func (r *Runs) start(topicID int64, question, runtimeName string) error {
	rt, err := r.newRuntime(runtimeName)
	if err != nil {
		return err
	}

	r.mu.Lock()
	if r.going[topicID] {
		r.mu.Unlock()

		return ErrRunGoing
	}

	r.going[topicID] = true
	r.mu.Unlock()

	hub := run.NewHub()
	subCtx, unsubscribe := context.WithCancel(r.ctx)
	events := hub.Subscribe(subCtx, topicID)
	forwarded := make(chan struct{})
	ended := false // a done or failed event reached the window

	go func() {
		defer close(forwarded)

		for e := range events {
			ended = ended || e.Step == run.StepDone || e.Step == run.StepFailed
			r.emit(RunEvent, e)
		}
	}()

	runner := &run.Runner{Store: r.store, Source: r.source, Runtime: rt, Events: hub, Now: r.now, Scorer: r.Scorer}

	r.wg.Go(func() {
		// The Run's error is recorded on the Run and sent as its last event; nothing else waits for it.
		runID, err := runner.Run(r.ctx, topicID, question)

		unsubscribe()
		<-forwarded

		// A Run that could not be started or finished in the store sends no last event either.
		// The hub drops events for a reader that falls behind, the last one included; the window still learns how the
		// Run ended (CodeRabbit on #15).
		switch {
		case ended:
		case err != nil:
			r.emit(RunEvent, run.Event{TopicID: topicID, RunID: runID, Step: run.StepFailed, Message: err.Error()})
		default:
			r.emit(RunEvent, run.Event{TopicID: topicID, RunID: runID, Step: run.StepDone})
		}

		r.mu.Lock()
		delete(r.going, topicID)
		empty, onEmpty := len(r.going) == 0, r.onEmpty
		r.mu.Unlock()

		if empty && onEmpty != nil {
			onEmpty()
		}
	})

	return nil
}

func (r *Runs) isGoing(topicID int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.going[topicID]
}

// whileIdle runs fn while no Run of the Topic is going, and keeps any from starting until fn returns, so deleting a
// Topic and starting a Run on it cannot interleave (CodeRabbit on #15).
func (r *Runs) whileIdle(topicID int64, fn func() error) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.going[topicID] {
		return ErrRunGoing
	}

	return fn()
}

// Service holds the operations the window calls (issue #6, "The operations").
type Service struct {
	store *store.Store
	runs  *Runs
	setup func(ctx context.Context) Setup
	// checkGeminiKey asks Google whether a key works; tests replace it.
	checkGeminiKey func(ctx context.Context, key string) error
}

// NewService returns the window's operations.
func NewService(st *store.Store, runs *Runs) *Service {
	return &Service{
		store: st, runs: runs, setup: findTools,
		checkGeminiKey: func(ctx context.Context, key string) error { return runtime.Gemini{Key: key}.CheckKey(ctx) },
	}
}

// Topic is one Topic in the sidebar.
type Topic struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	CreatedAt int64  `json:"createdAt"`
}

// Run is one Run of a Topic.
type Run struct {
	ID         int64  `json:"id"`
	Question   string `json:"question"`
	Runtime    string `json:"runtime"`
	Status     string `json:"status"`
	Error      string `json:"error"`
	StartedAt  int64  `json:"startedAt"`
	FinishedAt int64  `json:"finishedAt"`
	// Answered says the Run wrote its answer (issue #52); an empty Answer then means no thread was found.
	Answered   bool           `json:"answered"`
	Answer     string         `json:"answer"`
	AnsweredAt int64          `json:"answeredAt"`
	Sources    []AnswerSource `json:"sources"`
}

// AnswerSource is a thread an answer cites, by its number in the answer.
type AnswerSource struct {
	Number   int64  `json:"number"`
	ThreadID int64  `json:"threadId"`
	Title    string `json:"title"`
	Link     string `json:"link"`
	PostedAt int64  `json:"postedAt"`
}

// TopicDetail is a Topic with its Runs, newest first, whether one is going, and how many Posts and Authors it holds
// (the header of screen 04).
type TopicDetail struct {
	Topic

	Runs    []Run `json:"runs"`
	Going   bool  `json:"going"`
	Posts   int64 `json:"posts"`
	Authors int64 `json:"authors"`
}

// ListTopics returns the sidebar's Topics, newest first.
func (s *Service) ListTopics(ctx context.Context) ([]Topic, error) {
	rows, err := s.store.ListTopics(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing topics: %w", err)
	}

	topics := make([]Topic, 0, len(rows))
	for _, t := range rows {
		topics = append(topics, Topic{ID: t.ID, Title: t.Title, CreatedAt: t.CreatedAt})
	}

	return topics, nil
}

// StartTopic makes a Topic from its first question, titled with the question, and starts its first Run.
func (s *Service) StartTopic(ctx context.Context, question string) (Topic, error) {
	question = strings.TrimSpace(question)
	if question == "" {
		return Topic{}, errors.New("the question is empty")
	}

	title := question
	if runes := []rune(title); len(runes) > maxTitle {
		title = string(runes[:maxTitle-1]) + "…"
	}

	t, err := s.store.CreateTopic(ctx, db.CreateTopicParams{Title: title, CreatedAt: s.runs.now().UnixMilli()})
	if err != nil {
		return Topic{}, fmt.Errorf("creating the topic: %w", err)
	}

	if err := s.Ask(ctx, t.ID, question); err != nil {
		return Topic{}, err
	}

	return Topic{ID: t.ID, Title: t.Title, CreatedAt: t.CreatedAt}, nil
}

// GetTopic returns a Topic with its Runs.
func (s *Service) GetTopic(ctx context.Context, id int64) (TopicDetail, error) {
	t, err := s.store.GetTopic(ctx, id)
	if err != nil {
		return TopicDetail{}, fmt.Errorf("reading topic %d: %w", id, err)
	}

	rows, err := s.store.ListRuns(ctx, id)
	if err != nil {
		return TopicDetail{}, fmt.Errorf("listing runs: %w", err)
	}

	counts, err := s.store.TopicCounts(ctx, id)
	if err != nil {
		return TopicDetail{}, fmt.Errorf("counting posts: %w", err)
	}

	detail := TopicDetail{
		Topic: Topic{ID: t.ID, Title: t.Title, CreatedAt: t.CreatedAt}, Runs: make([]Run, 0, len(rows)),
		Going: s.runs.isGoing(id), Posts: counts.Posts, Authors: counts.Authors,
	}

	for i, r := range rows {
		run := Run{
			ID: r.ID, Question: r.Question, Runtime: r.Runtime, Status: r.Status, Error: r.Error.String,
			StartedAt: r.StartedAt, FinishedAt: r.FinishedAt.Int64, Answered: r.Answer.Valid, Answer: r.Answer.String,
			AnsweredAt: r.AnsweredAt.Int64, Sources: []AnswerSource{},
		}

		// The page shows the latest Run's answer (screen 04c); the earlier ones are read when it shows them.
		if i == 0 && r.Answer.Valid {
			sources, err := s.store.ListAnswerSources(ctx, r.ID)
			if err != nil {
				return TopicDetail{}, fmt.Errorf("listing the answer's sources: %w", err)
			}

			for _, src := range sources {
				run.Sources = append(run.Sources, AnswerSource{
					Number: src.Number, ThreadID: src.ThreadID, Title: src.Title, Link: src.Link, PostedAt: src.PostedAt,
				})
			}
		}

		detail.Runs = append(detail.Runs, run)
	}

	return detail, nil
}

// DeleteTopic deletes a Topic and everything its Runs added; a Topic with a Run going is kept.
func (s *Service) DeleteTopic(ctx context.Context, id int64) error {
	err := s.runs.whileIdle(id, func() error {
		return s.store.Tx(ctx, func(q *db.Queries) error {
			if _, err := q.DeleteTopic(ctx, id); err != nil {
				return fmt.Errorf("deleting topic %d: %w", id, err)
			}

			// Authors no other Topic uses go too (ADR on keeping Posts, decision 3).
			if err := q.DeleteUnusedAuthors(ctx); err != nil {
				return fmt.Errorf("deleting unused authors: %w", err)
			}

			return nil
		})
	})
	if errors.Is(err, ErrRunGoing) {
		return err
	}

	if err != nil {
		return fmt.Errorf("deleting the topic: %w", err)
	}

	return nil
}

// Ask starts a Run of another question on the Topic, with the Runtime in the settings. Its progress arrives as
// RunEvent events.
func (s *Service) Ask(ctx context.Context, topicID int64, question string) error {
	question = strings.TrimSpace(question)
	if question == "" {
		return errors.New("the question is empty")
	}

	if _, err := s.store.GetTopic(ctx, topicID); err != nil {
		return fmt.Errorf("reading topic %d: %w", topicID, err)
	}

	settings, err := s.Settings(ctx)
	if err != nil {
		return err
	}

	// The Run outlives this call: it follows the app's lifetime, not the window's request.
	return s.runs.start(topicID, question, settings.Runtime) //nolint:contextcheck // See above.
}

// Node is one Entity of the graph, with the number of Posts it rests on.
type Node struct {
	// ID is unique across both kinds: "e<id>" for an Entity, "c<id>" for a Claim.
	ID string `json:"id"`
	// Kind is "entity" or "claim"; Ref is its id in the store.
	Kind string `json:"kind"`
	Ref  int64  `json:"ref"`
	Name string `json:"name"`
	// Type is the Entity's type, a key of internal/nodetype; a Claim's is "claim".
	Type string `json:"type"`
	// TypeName, Icon, Color and Shadow draw an Entity as the Figma "Graph node" variant of its type (TypeName is the
	// variant's English name, for a type the interface has no label for); a Claim has none.
	TypeName    string `json:"typeName"`
	Icon        string `json:"icon"`
	Color       string `json:"color"`
	Shadow      string `json:"shadow"`
	Description string `json:"description"`
	// Posts is how many Posts an Entity rests on; Authors how many people back a Claim.
	Posts   int64 `json:"posts"`
	Authors int64 `json:"authors"`
	// Ad marks a Claim whose every Post is flagged as advertising.
	Ad bool `json:"ad"`
}

// Link is one edge of the graph: a Relationship between two Entities, or a Claim to its Entity.
type Link struct {
	Source      string `json:"source"`
	Target      string `json:"target"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
}

// Graph is a Topic's graph in the shape 3d-force-graph reads.
type Graph struct {
	Nodes []Node `json:"nodes"`
	Links []Link `json:"links"`
}

func entityNode(id int64) string { return fmt.Sprintf("e%d", id) }

// Graph returns a Topic's graph: its Entities and Relationships, and its Claims hung on their Entity (screen 04).
func (s *Service) Graph(ctx context.Context, topicID int64) (Graph, error) {
	var (
		entities []db.GraphNodesRow
		claims   []db.GraphClaimsRow
		links    []db.Relationship
	)

	// One transaction, so a Run storing a batch in between cannot give a Claim whose Entity is missing (CodeRabbit on
	// #17).
	err := s.store.Tx(ctx, func(q *db.Queries) error {
		var err error

		if entities, err = q.GraphNodes(ctx, topicID); err != nil {
			return fmt.Errorf("reading the graph's entities: %w", err)
		}

		if claims, err = q.GraphClaims(ctx, topicID); err != nil {
			return fmt.Errorf("reading the graph's claims: %w", err)
		}

		if links, err = q.ListRelationships(ctx, topicID); err != nil {
			return fmt.Errorf("reading the graph's links: %w", err)
		}

		return nil
	})
	if err != nil {
		return Graph{}, err
	}

	g := Graph{Nodes: make([]Node, 0, len(entities)+len(claims)), Links: make([]Link, 0, len(links)+len(claims))}

	for _, n := range entities {
		t := nodetype.Lookup(n.Type)
		g.Nodes = append(g.Nodes, Node{
			ID: entityNode(n.ID), Kind: "entity", Ref: n.ID, Name: n.Name, Type: t.Key, TypeName: t.Name, Icon: t.Icon,
			Color: t.Color, Shadow: t.Shadow, Description: n.Description, Posts: n.Posts,
		})
	}

	for _, c := range claims {
		id := fmt.Sprintf("c%d", c.ID)
		g.Nodes = append(g.Nodes, Node{
			ID: id, Kind: "claim", Ref: c.ID, Name: c.Text, Type: "claim", Authors: c.Authors, Ad: c.AllAds == 1,
		})
		g.Links = append(g.Links, Link{Source: id, Target: entityNode(c.EntityID), Kind: "claim"})
	}

	for _, l := range links {
		g.Links = append(g.Links, Link{
			Source: entityNode(l.SourceID), Target: entityNode(l.TargetID), Kind: "relationship",
			Description: l.Description,
		})
	}

	return g, nil
}

// Claim is a Claim about an Entity, its distinct Authors and the Posts behind it.
type Claim struct {
	ID      int64  `json:"id"`
	Text    string `json:"text"`
	Authors int64  `json:"authors"`
	// Ad marks a Claim whose every Post is flagged as advertising.
	Ad      bool     `json:"ad"`
	PostIDs []string `json:"postIds"`
}

// Post is a post or comment behind an Entity.
type Post struct {
	ID       string `json:"id"`
	ParentID string `json:"parentId"`
	Author   string `json:"author"`
	Text     string `json:"text"`
	Link     string `json:"link"`
	PostedAt int64  `json:"postedAt"`
	Ad       bool   `json:"ad"`
}

// EntityDetail is what the node panel shows (screen 04): the Entity, how many people mention it, how many Posts it
// rests on and when the newest was written, its Claims, and the Posts behind it.
type EntityDetail struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Type        string  `json:"type"`
	TypeName    string  `json:"typeName"`
	Icon        string  `json:"icon"`
	Color       string  `json:"color"`
	Shadow      string  `json:"shadow"`
	Description string  `json:"description"`
	Authors     int64   `json:"authors"`
	PostCount   int64   `json:"postCount"`
	Newest      int64   `json:"newest"`
	Claims      []Claim `json:"claims"`
	Posts       []Post  `json:"posts"`
}

// Entity returns an Entity with its Claims and Posts.
func (s *Service) Entity(ctx context.Context, id int64) (EntityDetail, error) {
	e, err := s.store.GetEntity(ctx, id)
	if err != nil {
		return EntityDetail{}, fmt.Errorf("reading entity %d: %w", id, err)
	}

	claims, err := s.store.ListEntityClaims(ctx, id)
	if err != nil {
		return EntityDetail{}, fmt.Errorf("listing claims: %w", err)
	}

	posts, err := s.store.ListEntityPosts(ctx, id)
	if err != nil {
		return EntityDetail{}, fmt.Errorf("listing posts: %w", err)
	}

	t := nodetype.Lookup(e.Type)
	d := EntityDetail{
		ID: e.ID, Name: e.Name, Type: t.Key, TypeName: t.Name, Icon: t.Icon, Color: t.Color, Shadow: t.Shadow,
		Description: e.Description, PostCount: int64(len(posts)),
		Claims: make([]Claim, 0, len(claims)), Posts: make([]Post, 0, len(posts)),
	}

	for _, c := range claims {
		d.Claims = append(d.Claims, Claim{
			ID: c.ID, Text: c.Text, Authors: c.Authors, Ad: c.AllAds == 1, PostIDs: strings.Split(c.PostIds, ","),
		})
	}

	authors := map[string]bool{}

	for _, p := range posts {
		authors[p.Author] = true
		d.Newest = max(d.Newest, p.PostedAt)
		d.Posts = append(d.Posts, Post{
			ID: p.SourceID, ParentID: p.ParentSourceID.String, Author: p.Author, Text: p.Text, Link: p.Link,
			PostedAt: p.PostedAt, Ad: p.IsAd == 1,
		})
	}

	d.Authors = int64(len(authors))

	return d, nil
}

// Search is one search of a Run: where it ran ("voz-index") and the keyword.
type Search struct {
	Place string `json:"place"`
	Query string `json:"query"`
	Found int64  `json:"found"`
	New   int64  `json:"new"`
	Error string `json:"error"`
}

// Searches returns what a Run searched, for the Run errors screens.
func (s *Service) Searches(ctx context.Context, runID int64) ([]Search, error) {
	rows, err := s.store.ListSearches(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("listing searches: %w", err)
	}

	out := make([]Search, 0, len(rows))
	for _, r := range rows {
		out = append(out, Search{Place: r.Place, Query: r.Query, Found: r.Found, New: r.New, Error: r.Error.String})
	}

	return out, nil
}
