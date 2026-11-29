// Package run drives a Run (issue #5): from a question to a Topic's graph, through Arctic Shift and the model. Go
// drives the steps and the model is called to plan and to extract, each time with text in and JSON out (issue #1, "A
// Run"; GraphRAG's indexing workflows). The numbers below were set from what was measured on 2026-11-29 (issue #5).
package run

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/AnhTuan2111/nichegraph/internal/runtime"
	"github.com/AnhTuan2111/nichegraph/internal/source/arcticshift"
	"github.com/AnhTuan2111/nichegraph/internal/store"
	"github.com/AnhTuan2111/nichegraph/internal/store/db"
)

const (
	// maxSearches caps the searches of one Run: on 2026-11-29 all 21 Posts came within the first 11 of 39 searches.
	maxSearches = 20
	// maxDrySearches stops the search earlier, after this many searches in a row found no Post the Run did not
	// have; the longest such stretch measured before a new Post was 6.
	maxDrySearches = 10
	// maxNewPosts caps the new Posts one Run reads comments for and extracts; a tree took about 1.2 seconds, so the cap
	// bounds the extract calls more than the reading (estimated, to be tuned).
	maxNewPosts = 100
	// recheckAfter is how old a Topic's last check may be before a Run reads its Posts again by id: Reddit recommends
	// deleting stored user data within 48 hours (ADR on keeping Posts, decision 4).
	recheckAfter = 48 * time.Hour
)

// ErrSourceBusy fails a Run whose every search failed (the screen "Arctic Shift overloaded" in #1).
var ErrSourceBusy = errors.New("every search failed: arctic shift is busy")

// ErrRunGoing refuses a Run on a Topic that already has one going.
var ErrRunGoing = errors.New("the topic already has a run going")

// Source is where Posts come from; *arcticshift.Client is the real one, tests use a fake.
type Source interface {
	SearchPosts(ctx context.Context, subreddit, query string) ([]arcticshift.Post, error)
	Comments(ctx context.Context, postID string) ([]arcticshift.Post, error)
	Gone(ctx context.Context, ids []string) (map[string]bool, error)
}

// Runner runs Runs.
type Runner struct {
	Store   *store.Store
	Source  Source
	Runtime runtime.Runtime
	// Events receives the Runs' progress; nil sends it nowhere.
	Events *Hub
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// Run makes one Run of the question on the Topic and returns its id. A Run that fails keeps what it stored before
// failing and records the error; the returned error is the same.
func (r *Runner) Run(ctx context.Context, topicID int64, question string) (int64, error) {
	started, err := r.Store.StartRun(ctx, db.StartRunParams{
		TopicID: topicID, Question: question, Runtime: r.Runtime.Name(), StartedAt: r.millis(),
	})
	if store.IsConflict(err) {
		return 0, ErrRunGoing
	}

	if err != nil {
		return 0, fmt.Errorf("starting the run: %w", err)
	}

	w := &work{Runner: r, topicID: topicID, runID: started.ID, question: question}

	runErr := w.do(ctx)

	status, message := "succeeded", ""
	if runErr != nil {
		status, message = "failed", runErr.Error()
	}

	// The Run is finished even when ctx was canceled, so it does not stay "running".
	finishCtx := context.WithoutCancel(ctx)

	if _, err := r.Store.FinishRun(finishCtx, db.FinishRunParams{
		Status: status, Error: store.NullString(message), FinishedAt: store.NullInt64(r.millis()), ID: started.ID,
	}); err != nil {
		return started.ID, errors.Join(runErr, fmt.Errorf("finishing the run: %w", err))
	}

	if runErr != nil {
		w.publish(Event{Step: StepFailed, Message: message})

		return started.ID, runErr
	}

	w.publish(Event{Step: StepDone, Posts: w.stored})

	return started.ID, nil
}

func (r *Runner) millis() int64 {
	if r.Now != nil {
		return r.Now().UnixMilli()
	}

	return time.Now().UnixMilli()
}

// work is one Run in progress.
type work struct {
	*Runner

	topicID  int64
	runID    int64
	question string
	stored   int
}

func (w *work) publish(e Event) {
	e.TopicID, e.RunID = w.topicID, w.runID
	w.Events.Publish(e)
}

func (w *work) do(ctx context.Context) error {
	w.check(ctx)

	w.publish(Event{Step: StepPlan})

	plan, err := runtime.Plan(ctx, w.Runtime, w.question)
	if err != nil {
		return err
	}

	found, err := w.search(ctx, plan)
	if err != nil {
		return err
	}

	threads := w.comments(ctx, found)

	return w.extract(ctx, threads)
}

// check reads the Topic's Posts again by id when the last check is older than recheckAfter, and deletes those now
// deleted or removed on Reddit with what rests on them alone (ADR, decision 4). A failed check is reported and leaves
// the time unchanged, and the Run goes on.
func (w *work) check(ctx context.Context) {
	topic, err := w.Store.GetTopic(ctx, w.topicID)
	if err != nil {
		w.publish(Event{Step: StepCheck, Message: "reading the topic: " + err.Error()})

		return
	}

	now := w.millis()
	if topic.PostsCheckedAt.Valid && now-topic.PostsCheckedAt.Int64 < recheckAfter.Milliseconds() {
		return
	}

	ids, err := w.Store.ListPostRedditIDs(ctx, w.topicID)
	if err != nil {
		w.publish(Event{Step: StepCheck, Message: "listing posts: " + err.Error()})

		return
	}

	w.publish(Event{Step: StepCheck, Total: len(ids)})

	gone := map[string]bool{}

	if len(ids) > 0 {
		gone, err = w.Source.Gone(ctx, ids)
		if err != nil {
			w.publish(Event{Step: StepCheck, Message: "checking posts: " + err.Error()})

			return
		}
	}

	err = w.Store.Tx(ctx, func(q *db.Queries) error {
		for id := range gone {
			if err := q.DeletePost(ctx, db.DeletePostParams{TopicID: w.topicID, RedditID: id}); err != nil {
				return fmt.Errorf("deleting %s: %w", id, err)
			}
		}

		if len(gone) > 0 {
			if err := deleteWithoutPosts(ctx, q, w.topicID); err != nil {
				return err
			}
		}

		return q.SetPostsChecked(ctx, db.SetPostsCheckedParams{PostsCheckedAt: store.NullInt64(now), ID: w.topicID})
	})
	if err != nil {
		w.publish(Event{Step: StepCheck, Message: err.Error()})

		return
	}

	w.publish(Event{Step: StepCheck, Done: len(ids), Total: len(ids), Message: fmt.Sprintf("%d deleted", len(gone))})
}

func deleteWithoutPosts(ctx context.Context, q *db.Queries, topicID int64) error {
	for _, del := range []func(context.Context, int64) error{
		q.DeleteClaimsWithoutPosts, q.DeleteRelationshipsWithoutPosts, q.DeleteEntitiesWithoutPosts,
	} {
		if err := del(ctx, topicID); err != nil {
			return fmt.Errorf("deleting items left without posts: %w", err)
		}
	}

	if err := q.DeleteUnusedAuthors(ctx); err != nil {
		return fmt.Errorf("deleting unused authors: %w", err)
	}

	return nil
}

// search runs the plan keyword by keyword, each keyword in every subreddit, one request at a time, until maxSearches,
// or maxDrySearches in a row found nothing new. It returns the Posts the Topic does not have, in the order found.
func (w *work) search(ctx context.Context, plan runtime.PlanResult) ([]arcticshift.Post, error) {
	known, err := w.Store.ListPostRedditIDs(ctx, w.topicID)
	if err != nil {
		return nil, fmt.Errorf("listing posts: %w", err)
	}

	seen := make(map[string]bool, len(known))
	for _, id := range known {
		seen[id] = true
	}

	var (
		found            []arcticshift.Post
		searches, failed int
		dry              int
		total            = min(maxSearches, len(plan.Queries)*len(plan.Subreddits))
	)

search:
	for _, query := range plan.Queries {
		for _, subreddit := range plan.Subreddits {
			if searches == maxSearches || dry == maxDrySearches {
				break search
			}

			if err := ctx.Err(); err != nil {
				return nil, fmt.Errorf("searching: %w", err)
			}

			searches++

			posts, err := w.Source.SearchPosts(ctx, subreddit, query)

			fresh := 0

			for _, p := range posts {
				if !seen[p.ID] {
					seen[p.ID] = true
					found = append(found, p)
					fresh++
				}
			}

			message := ""
			if err != nil {
				failed++
				message = err.Error()
			}

			if fresh == 0 {
				dry++
			} else {
				dry = 0
			}

			if err := w.Store.AddSearch(ctx, db.AddSearchParams{
				RunID: w.runID, Subreddit: subreddit, Query: query, Found: int64(len(posts)), New: int64(fresh),
				Error: store.NullString(message), SearchedAt: w.millis(),
			}); err != nil {
				return nil, fmt.Errorf("recording a search: %w", err)
			}

			w.publish(Event{Step: StepSearch, Done: searches, Total: total, Posts: len(found), Message: message})
		}
	}

	if searches > 0 && failed == searches {
		return nil, ErrSourceBusy
	}

	return found, nil
}

// comments reads the comment tree of each new Post, up to maxNewPosts. A tree that fails is reported and its Post is
// kept without comments; a tree with collapsed comments keeps what was read.
func (w *work) comments(ctx context.Context, found []arcticshift.Post) []thread {
	found = found[:min(len(found), maxNewPosts)]
	threads := make([]thread, 0, len(found))

	for i, p := range found {
		comments, err := w.Source.Comments(ctx, p.ID)

		message := ""
		if err != nil {
			message = err.Error()
			if !errors.Is(err, arcticshift.ErrIncomplete) {
				comments = nil
			}
		}

		threads = append(threads, thread{post: p, comments: comments})
		w.publish(Event{Step: StepComments, Done: i + 1, Total: len(found), Message: message})
	}

	return threads
}

// extract sends the new Posts to the model in batches and merges each batch, with its Posts, into the Topic's graph in
// one transaction; the parts of a long thread are stored together. A batch that fails leaves its Posts unstored, so a
// later Run finds them again.
func (w *work) extract(ctx context.Context, threads []thread) error {
	all := batches(threads)

	var pending []part

	for i, b := range all {
		w.publish(Event{Step: StepExtract, Done: i, Total: len(all), Posts: w.stored})

		existing, err := w.Store.ListEntities(ctx, w.topicID)
		if err != nil {
			return fmt.Errorf("listing entities: %w", err)
		}

		in := runtime.ExtractInput{Question: w.question}
		for _, e := range existing {
			in.Entities = append(in.Entities, runtime.EntityInput{Name: e.Name, Type: e.Type})
		}

		// Entities taken from earlier parts of the same thread are not stored yet; the model still reuses their names.
		for _, done := range pending {
			for _, e := range done.result.Entities {
				in.Entities = append(in.Entities, runtime.EntityInput{Name: e.Name, Type: e.Type})
			}
		}

		for _, p := range b.posts {
			in.Posts = append(in.Posts, runtime.PostInput{ID: p.ID, ParentID: p.ParentID, Author: p.Author, Text: p.Text})
		}

		result, err := runtime.Extract(ctx, w.Runtime, in)
		if err != nil {
			return err
		}

		pending = append(pending, part{posts: b.posts, result: result})
		if b.continues {
			continue
		}

		// stored maps each Post stored in this transaction to its id, shared by a thread's parts, so a post that heads
		// every part is stored and counted once (CodeRabbit on #13).
		stored := map[string]int64{}

		if err := w.Store.Tx(ctx, func(q *db.Queries) error {
			clear(stored)

			for _, done := range pending {
				// Read inside the transaction, so a part sees the Entities an earlier part of its thread stored.
				known, err := q.ListEntities(ctx, w.topicID)
				if err != nil {
					return fmt.Errorf("listing entities: %w", err)
				}

				if err := w.merge(ctx, q, done.posts, known, done.result, stored); err != nil {
					return err
				}
			}

			return nil
		}); err != nil {
			return fmt.Errorf("storing batch %d: %w", i+1, err)
		}

		w.stored += len(stored)
		pending = nil
	}

	w.publish(Event{Step: StepExtract, Done: len(all), Total: len(all), Posts: w.stored})

	return nil
}

// part is an extracted batch waiting to be stored with the rest of its thread.
type part struct {
	posts  []arcticshift.Post
	result runtime.ExtractResult
}

// merge stores a batch's Posts and the graph the model took from them (issue #1, step 5). An item that names no Post
// of the batch, or an Entity neither the batch nor the Topic has, is dropped: every item stands for "someone wrote
// this in this Post" (issue #1, step 4).
func (w *work) merge(ctx context.Context, q *db.Queries, batch []arcticshift.Post, existing []db.Entity,
	result runtime.ExtractResult, stored map[string]int64,
) error {
	// postIDs holds this batch's Posts only: an item may rest only on what the model was shown.
	postIDs := map[string]int64{}

	for _, p := range batch {
		if id, ok := stored[p.ID]; ok {
			postIDs[p.ID] = id // a long thread's post heads each of its parts

			continue
		}

		authorID, err := q.UpsertAuthor(ctx, p.Author)
		if err != nil {
			return fmt.Errorf("storing author %s: %w", p.Author, err)
		}

		id, err := q.AddPost(ctx, db.AddPostParams{
			TopicID: w.topicID, RunID: w.runID, RedditID: p.ID, ParentRedditID: store.NullString(p.ParentID),
			AuthorID: authorID, Text: p.Text, Link: p.Link, PostedAt: p.CreatedAt.UnixMilli(), IsAd: boolInt(isAd(p.Text)),
		})
		if err != nil {
			return fmt.Errorf("storing post %s: %w", p.ID, err)
		}

		postIDs[p.ID] = id
		stored[p.ID] = id
	}

	// A type keeps the icon it was first given: the model names a type's icon only in the batch where it lists the
	// type, so a later batch may use the type without it (seen in the first real Run, 2026-11-29).
	icons := map[string]string{}

	for _, e := range existing {
		if icons[e.Type] == "" {
			icons[e.Type] = e.Icon
		}
	}

	for _, t := range result.Types {
		if icons[t.Name] == "" {
			icons[t.Name] = t.Icon
		}
	}

	// entities maps a normalised name to the Entity's id, the Topic's first, then the batch's.
	entities := map[string]int64{}
	for _, e := range existing {
		if _, ok := entities[e.NormName]; !ok {
			entities[e.NormName] = e.ID
		}
	}

	for _, e := range result.Entities {
		posts := keep(e.PostIDs, postIDs)
		name := strings.TrimSpace(e.Name)

		if len(posts) == 0 || name == "" || strings.TrimSpace(e.Type) == "" {
			continue
		}

		id, err := q.UpsertEntity(ctx, db.UpsertEntityParams{
			TopicID: w.topicID, RunID: w.runID, Name: name, NormName: normalize(name), Type: strings.TrimSpace(e.Type),
			Icon: icons[e.Type], Description: strings.TrimSpace(e.Description),
		})
		if err != nil {
			return fmt.Errorf("storing entity %q: %w", name, err)
		}

		entities[normalize(name)] = id

		for _, p := range posts {
			if err := q.LinkEntityPost(ctx, db.LinkEntityPostParams{EntityID: id, PostID: p, RunID: w.runID}); err != nil {
				return fmt.Errorf("linking entity %q: %w", name, err)
			}
		}
	}

	for _, rel := range result.Relationships {
		posts := keep(rel.PostIDs, postIDs)
		source, okSource := entities[normalize(rel.Source)]
		target, okTarget := entities[normalize(rel.Target)]

		if len(posts) == 0 || !okSource || !okTarget || source == target {
			continue
		}

		id, err := q.UpsertRelationship(ctx, db.UpsertRelationshipParams{
			TopicID: w.topicID, RunID: w.runID, SourceID: source, TargetID: target,
			Description: strings.TrimSpace(rel.Description),
		})
		if err != nil {
			return fmt.Errorf("storing relationship %q-%q: %w", rel.Source, rel.Target, err)
		}

		for _, p := range posts {
			if err := q.LinkRelationshipPost(ctx, db.LinkRelationshipPostParams{
				RelationshipID: id, PostID: p, RunID: w.runID,
			}); err != nil {
				return fmt.Errorf("linking relationship: %w", err)
			}

			// A Post that relates two Entities writes about both, so each rests on it too; otherwise deleting their
			// first Post would delete them and, by cascade, this Relationship (CodeRabbit on #13).
			if err := w.linkEntity(ctx, q, source, p); err != nil {
				return err
			}

			if err := w.linkEntity(ctx, q, target, p); err != nil {
				return err
			}
		}
	}

	for _, c := range result.Claims {
		posts := keep(c.PostIDs, postIDs)
		entity, ok := entities[normalize(c.Entity)]
		text := strings.TrimSpace(c.Text)

		if len(posts) == 0 || !ok || text == "" {
			continue
		}

		id, err := q.UpsertClaim(ctx, db.UpsertClaimParams{
			TopicID: w.topicID, RunID: w.runID, EntityID: entity, Text: text, NormText: normalize(text),
		})
		if err != nil {
			return fmt.Errorf("storing claim %q: %w", text, err)
		}

		for _, p := range posts {
			if err := q.LinkClaimPost(ctx, db.LinkClaimPostParams{ClaimID: id, PostID: p, RunID: w.runID}); err != nil {
				return fmt.Errorf("linking claim: %w", err)
			}

			// The Claim's Post writes about its Entity, so the Entity rests on it too, for the same reason.
			if err := w.linkEntity(ctx, q, entity, p); err != nil {
				return err
			}
		}
	}

	return nil
}

func (w *work) linkEntity(ctx context.Context, q *db.Queries, entityID, postID int64) error {
	err := q.LinkEntityPost(ctx, db.LinkEntityPostParams{EntityID: entityID, PostID: postID, RunID: w.runID})
	if err != nil {
		return fmt.Errorf("linking entity %d: %w", entityID, err)
	}

	return nil
}

// keep returns the store ids of the named Posts that are in the batch.
func keep(names []string, batch map[string]int64) []int64 {
	var ids []int64

	for _, n := range names {
		if id, ok := batch[n]; ok {
			ids = append(ids, id)
		}
	}

	return ids
}

// normalize is how two spellings of one name are compared: Unicode NFC, lower case, single spaces. A name spelled
// differently ("homestay Mây" for "Mây Homestay") is matched by the model, which is shown the Topic's Entities (#1).
func normalize(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(norm.NFC.String(s))), " ")
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}

	return 0
}
