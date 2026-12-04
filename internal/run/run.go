// Package run drives a Run (issue #5): from a question to a Topic's graph, through Voz and the model (issue #49,
// design in #48). Go drives the steps and the model is called to plan and to extract, each time with text in and JSON
// out (issue #1, "A Run"; GraphRAG's indexing workflows). Voz replaced Reddit on 2026-12-02 (owner).
package run

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/AnhTuan2111/nichegraph/internal/nodetype"
	"github.com/AnhTuan2111/nichegraph/internal/runtime"
	"github.com/AnhTuan2111/nichegraph/internal/source/voz"
	"github.com/AnhTuan2111/nichegraph/internal/store"
	"github.com/AnhTuan2111/nichegraph/internal/store/db"
)

const (
	// maxThreads caps the threads one Run reads and extracts: at most 40 (issue #48, item 6), a first number to tune
	// once #47's grading runs on Voz.
	maxThreads = 40
	// perKeyword is how many threads one keyword may bring from the title index. The measure of 2026-12-02 graded the
	// best 10 of each question; 20 leaves room for the threads a Topic already has.
	perKeyword = 20
	// readers is how many threads are read at once; the Voz client also caps its requests in flight.
	readers = 4
	// indexMaxAge is how old the title index may be before a Run reads the sitemap's last part again (issue #48,
	// item 8). Voz rewrote its sitemap once on 2026-12-02 (lastmod 05:39 UTC) and it lagged 209 threads that day.
	indexMaxAge = 24 * time.Hour
	// recheckAfter is how old a Topic's last check may be before a Run reads its threads again (ADR on reading Voz,
	// decision 4: the 48 hours of the ADR on keeping Posts, kept for Voz).
	recheckAfter = 48 * time.Hour
	// unknownAuthor names a post whose article carries no author.
	unknownAuthor = "?"
)

// ErrSourceBusy fails a Run when Voz does not answer: its thread list could not be read and no title index was built
// before, or not one of the threads found could be read. The page shows it as "Voz không trả lời" (Figma, the screen
// that was "Arctic Shift quá tải" in #1).
var ErrSourceBusy = errors.New("voz is busy")

// ErrRunGoing refuses a Run on a Topic that already has one going.
var ErrRunGoing = errors.New("the topic already has a run going")

// Source is where Posts come from; *voz.Client is the real one, tests use a fake.
type Source interface {
	Titles(ctx context.Context, from int, each func(part, parts int, titles []voz.Title) error) error
	Thread(ctx context.Context, id int64) (voz.Thread, error)
	Gone(ctx context.Context, ids []int64) (map[int64]bool, error)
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
	// Scorer keeps the posts that help answer the question; nil keeps every post.
	Scorer Scorer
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

// do runs the steps. The answer comes first and the graph after it (issue #52, design in #48): the title index is
// read, the answer written from the best threads for the question, and meanwhile the model plans the graph's search,
// since the answer does not need the plan; the first build of the index takes about 20 seconds
// (docs/research/2026-12-02-reading-voz.md). Time comes first (owner, 2026-12-02).
//
// The index and the plan run beside the answer under a context of their own: when the Run ends early, as when the
// answer fails, they are canceled and waited for, so a failed Run holds no index lock and calls no model (CodeRabbit
// on #55).
func (w *work) do(ctx context.Context) error {
	w.check(ctx)

	var side sync.WaitGroup
	defer side.Wait()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	indexed := make(chan error, 1)

	side.Go(func() { indexed <- w.index(ctx) })

	type planned struct {
		plan runtime.PlanResult
		err  error
	}

	plans := make(chan planned, 1)

	w.publish(Event{Step: StepPlan})

	side.Go(func() {
		plan, err := runtime.Plan(ctx, w.Runtime, w.question)
		plans <- planned{plan, err}
	})

	answered, missed, err := w.answer(ctx, indexed)
	if err != nil {
		return err
	}

	p := <-plans
	if p.err != nil {
		return p.err
	}

	found, err := w.search(ctx, p.plan, answered, missed)
	if err != nil {
		return err
	}

	threads, err := w.read(ctx, found, answered)
	if err != nil {
		return err
	}

	return w.extract(ctx, w.pick(ctx, threads))
}

// check reads page 1 of the Topic's threads again when the last check is older than recheckAfter, and deletes the
// threads Voz now answers 404 for with what rests on them alone (ADR on reading Voz, decision 4). A failed check is
// reported and leaves the time unchanged, and the Run goes on.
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

	ids, err := w.knownThreads(ctx)
	if err != nil {
		w.publish(Event{Step: StepCheck, Message: "listing posts: " + err.Error()})

		return
	}

	w.publish(Event{Step: StepCheck, Total: len(ids)})

	gone := map[int64]bool{}

	if len(ids) > 0 {
		gone, err = w.Source.Gone(ctx, ids)
		if err != nil {
			w.publish(Event{Step: StepCheck, Message: "checking threads: " + err.Error()})

			return
		}
	}

	removed := make([]int64, 0, len(gone))
	for id := range gone {
		removed = append(removed, id)
	}

	// A gone thread leaves the title index too, so no Run reads it again, and before the check is recorded, so a check
	// cut off in between is made again rather than leaving its title behind (CodeRabbit on #50).
	if err := w.evict(ctx, removed); err != nil {
		w.publish(Event{Step: StepCheck, Message: err.Error()})

		return
	}

	err = w.Store.Tx(ctx, func(q *db.Queries) error {
		for id := range gone {
			if err := q.DeleteThreadPosts(ctx, db.DeleteThreadPostsParams{
				TopicID: w.topicID, Prefix: threadPrefix(id),
			}); err != nil {
				return fmt.Errorf("deleting thread %d: %w", id, err)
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

// evict takes threads Voz answered 404 for out of the title index, under the index lock, so a build or refresh going
// on at the same time does not add them back (CodeRabbit on #50).
func (w *work) evict(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}

	unlock, err := w.Store.LockVozIndex(ctx)
	if err != nil {
		return err
	}

	defer unlock()

	return w.Store.RemoveVozTitles(ctx, ids)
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

// threadPrefix is the start of the source ids of a Voz thread's Posts ("voz:<thread>:<post>").
func threadPrefix(id int64) string {
	return "voz:" + strconv.FormatInt(id, 10) + ":"
}

// knownThreads returns the Voz threads the Topic has Posts of, in order.
func (w *work) knownThreads(ctx context.Context) ([]int64, error) {
	ids, err := w.Store.ListPostSourceIDs(ctx, w.topicID)
	if err != nil {
		return nil, fmt.Errorf("listing posts: %w", err)
	}

	var threads []int64

	for _, id := range ids {
		parts := strings.Split(id, ":")
		if len(parts) != 3 || parts[0] != "voz" {
			continue
		}

		if thread, err := strconv.ParseInt(parts[1], 10, 64); err == nil {
			threads = append(threads, thread)
		}
	}

	slices.Sort(threads)

	return slices.Compact(threads), nil
}

// index builds the Voz title index from the sitemap on its first use, and later, once it is older than indexMaxAge,
// adds the threads of the sitemap's last part and of any new part. When Voz does not answer, an index built before
// is searched as it is; with none, the Run fails. The index is shared by every Topic, so one Run at a time builds or
// refreshes it, and a Run that waited reads the record the one before it left (CodeRabbit on #50).
func (w *work) index(ctx context.Context) error {
	unlock, err := w.Store.LockVozIndex(ctx)
	if err != nil {
		return err
	}

	defer unlock()

	record, built, err := w.Store.VozSitemap(ctx)
	if err != nil {
		return err
	}

	now := w.millis()
	if built && now-record.ReadAt < indexMaxAge.Milliseconds() {
		return nil
	}

	from, newest := 0, int64(0)

	if built {
		from, newest = int(record.Parts)-1, record.MaxThreadID
	} else if err := w.Store.ClearVozTitles(ctx); err != nil {
		return err // a build cut off before had no record; its titles go, so none is added twice
	}

	known, parts := newest, 0

	first := -1

	err = w.Source.Titles(ctx, from, func(part, total int, titles []voz.Title) error {
		if first < 0 {
			first = part // past the end of a sitemap that shrank, the Source starts at its last part
		}

		parts = total

		var (
			add []store.VozTitle
			top int64
		)

		for _, t := range titles {
			if t.ThreadID > known {
				add = append(add, store.VozTitle{ThreadID: t.ThreadID, Title: t.Title})
				top = max(top, t.ThreadID)
			}
		}

		if err := w.Store.AddVozTitles(ctx, add); err != nil {
			return err
		}

		// The newest thread moves only once its part is stored, so a part that failed is read again next time
		// (CodeRabbit on #50).
		newest = max(newest, top)
		w.publish(Event{Step: StepIndex, Done: part + 1 - first, Total: total - first})

		return nil
	})
	if err == nil && parts == 0 {
		err = errors.New("the sitemap gave no part to read")
	}

	if err != nil {
		w.publish(Event{Step: StepIndex, Message: err.Error()})

		if !built {
			return fmt.Errorf("%w: reading its thread list: %w", ErrSourceBusy, err)
		}

		// The index is searched as it is, and it is read again on the next Run since its time is left unchanged; the
		// threads stored before the failure are recorded so the next refresh starts after them.
		if newest > record.MaxThreadID {
			return w.Store.SetVozSitemap(ctx, db.SetVozSitemapParams{
				Parts: record.Parts, MaxThreadID: newest, ReadAt: record.ReadAt,
			})
		}

		return nil
	}

	return w.Store.SetVozSitemap(ctx, db.SetVozSitemapParams{Parts: int64(parts), MaxThreadID: newest, ReadAt: now})
}

// search looks up every keyword of the plan in the title index and returns the threads the Topic does not have, best
// first: the threads the answer read come first (issue #52), then a thread ranks where its best keyword placed it,
// newer threads first among equals; at most maxThreads, less the threads the answer asked Voz for in vain, so a Run
// asks for at most maxThreads threads in all (CodeRabbit on #55). The threads the Topic has, and those the answer
// tried, are left out before each keyword's perKeyword applies, so a keyword whose best threads were read by an
// earlier Run brings the next ones (CodeRabbit on #50).
func (w *work) search(ctx context.Context, plan runtime.PlanResult, answered []voz.Thread, missed []int64) (
	[]int64, error,
) {
	known, err := w.knownThreads(ctx)
	if err != nil {
		return nil, err
	}

	first := make([]int64, 0, len(answered))
	for _, t := range answered {
		first = append(first, t.ID)
	}

	known = append(append(known, first...), missed...)

	rank := map[int64]int{}

	for i, query := range plan.Queries {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("searching: %w", err)
		}

		titles, err := w.Store.SearchVozTitles(ctx, strings.Fields(voz.Fold(query)), perKeyword, known)
		if err != nil {
			return nil, err
		}

		fresh := 0

		for r, t := range titles {
			if best, seen := rank[t.ThreadID]; !seen {
				rank[t.ThreadID] = r
				fresh++
			} else if r < best {
				rank[t.ThreadID] = r
			}
		}

		if err := w.Store.AddSearch(ctx, db.AddSearchParams{
			RunID: w.runID, Place: "voz-index", Query: query, Found: int64(len(titles)), New: int64(fresh),
			SearchedAt: w.millis(),
		}); err != nil {
			return nil, fmt.Errorf("recording a search: %w", err)
		}

		w.publish(Event{Step: StepSearch, Done: i + 1, Total: len(plan.Queries)})
	}

	ids := make([]int64, 0, len(rank))
	for id := range rank {
		ids = append(ids, id)
	}

	slices.SortFunc(ids, func(a, b int64) int {
		return cmp.Or(cmp.Compare(rank[a], rank[b]), cmp.Compare(b, a))
	})

	ids = append(first, ids...)

	return ids[:min(len(ids), maxThreads-len(missed))], nil
}

// read reads the threads, readers at a time, and returns them in the order given; a thread the answer read is taken
// as it was read (issue #52). A thread that fails or is gone is reported and left out, and the Run fails only when not
// one thread could be read and Voz failed on at least one, as a Run failed only when every search failed before
// (issue #5). A gone thread leaves the title index, so later Runs reach the threads ranked after it instead of reading
// it again (CodeRabbit on #50).
func (w *work) read(ctx context.Context, ids []int64, answered []voz.Thread) ([]thread, error) {
	cached := map[int64]voz.Thread{}
	for _, t := range answered {
		cached[t.ID] = t
	}

	var (
		mu     sync.Mutex
		wg     sync.WaitGroup
		done   int
		failed error
		gone   []int64
		out    = make([]*thread, len(ids))
		jobs   = make(chan int)
	)

	for range min(readers, len(ids)) {
		wg.Add(1)

		go func() {
			defer wg.Done()

			for i := range jobs {
				t, ok := cached[ids[i]]

				var err error
				if !ok {
					t, err = w.Source.Thread(ctx, ids[i])
				}

				mu.Lock()
				done++

				message := ""

				switch {
				case errors.Is(err, voz.ErrGone):
					message = err.Error()
					gone = append(gone, ids[i])
				case err != nil:
					message = err.Error()

					if failed == nil {
						failed = err
					}
				case len(t.Posts) > 0:
					out[i] = &thread{post: t.Posts[0], comments: t.Posts[1:]}
				}

				w.publish(Event{Step: StepRead, Done: done, Total: len(ids), Message: message})
				mu.Unlock()
			}
		}()
	}

	for i := range ids {
		if ctx.Err() != nil {
			break
		}

		jobs <- i
	}

	close(jobs)
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("reading threads: %w", err)
	}

	if err := w.evict(ctx, gone); err != nil {
		w.publish(Event{Step: StepRead, Message: err.Error()})
	}

	threads := make([]thread, 0, len(ids))

	for _, t := range out {
		if t != nil {
			threads = append(threads, *t)
		}
	}

	if len(threads) == 0 && failed != nil {
		return nil, fmt.Errorf("%w: no thread could be read: %w", ErrSourceBusy, failed)
	}

	return threads, nil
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
	posts  []voz.Post
	result runtime.ExtractResult
}

// merge stores a batch's Posts and the graph the model took from them (issue #1, step 5). An item that names no Post
// of the batch, or an Entity neither the batch nor the Topic has, is dropped: every item stands for "someone wrote
// this in this Post" (issue #1, step 4).
func (w *work) merge(ctx context.Context, q *db.Queries, batch []voz.Post, existing []db.Entity,
	result runtime.ExtractResult, stored map[string]int64,
) error {
	// postIDs holds this batch's Posts only: an item may rest only on what the model was shown.
	postIDs := map[string]int64{}

	for _, p := range batch {
		if id, ok := stored[p.ID]; ok {
			postIDs[p.ID] = id // a long thread's post heads each of its parts

			continue
		}

		source, _, _ := strings.Cut(p.ID, ":")
		author := cmp.Or(p.Author, unknownAuthor)

		authorID, err := q.UpsertAuthor(ctx, db.UpsertAuthorParams{Source: source, Name: author})
		if err != nil {
			return fmt.Errorf("storing author %s: %w", author, err)
		}

		id, err := q.AddPost(ctx, db.AddPostParams{
			TopicID: w.topicID, RunID: w.runID, SourceID: p.ID, ParentSourceID: store.NullString(p.ParentID),
			AuthorID: authorID, Text: p.Text, Link: p.Link, PostedAt: p.CreatedAt.UnixMilli(), IsAd: boolInt(isAd(p.Text)),
		})
		if err != nil {
			return fmt.Errorf("storing post %s: %w", p.ID, err)
		}

		postIDs[p.ID] = id
		stored[p.ID] = id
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

		if len(posts) == 0 || name == "" {
			continue
		}

		// The type is a key of internal/nodetype, so the node is drawn as Figma draws it; a key the model made up
		// becomes "other".
		id, err := q.UpsertEntity(ctx, db.UpsertEntityParams{
			TopicID: w.topicID, RunID: w.runID, Name: name, NormName: normalize(name), Type: nodetype.Lookup(e.Type).Key,
			Description: strings.TrimSpace(e.Description),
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
