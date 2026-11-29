package arcticshift

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The answers in testdata were recorded once from the real API on 2026-11-29 (testdata/README.md) and are replayed
// here, as issue #3 asks.

type answer struct {
	status int
	header http.Header
	file   string
	body   string
}

// replay serves the answers in order, one per request, and keeps every request it saw.
type replay struct {
	t        *testing.T
	mu       sync.Mutex
	answers  []answer
	requests []*http.Request
}

func (r *replay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.requests = append(r.requests, req)

	if !assert.NotEmpty(r.t, r.answers, "more requests than answers") {
		http.Error(w, "no answer left", http.StatusInternalServerError)

		return
	}

	a := r.answers[0]
	if len(r.answers) > 1 {
		r.answers = r.answers[1:]
	}

	for k, v := range a.header {
		w.Header()[k] = v
	}

	body := []byte(a.body)
	if a.file != "" {
		var err error

		body, err = os.ReadFile(filepath.Join("testdata", a.file))
		if !assert.NoError(r.t, err) {
			http.Error(w, err.Error(), http.StatusInternalServerError)

			return
		}
	}

	w.WriteHeader(a.status)
	_, _ = w.Write(body)
}

// newClient returns a client of a replaying server, and the waits it was asked to make instead of sleeping.
func newClient(t *testing.T, answers ...answer) (*Client, *replay, *[]time.Duration) {
	t.Helper()

	r := &replay{t: t, answers: answers}
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)

	var waits []time.Duration

	c := New(srv.Client(), srv.URL)
	c.wait = func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)

		return nil
	}

	return c, r, &waits
}

func timeoutAnswer(reset string) answer {
	h := http.Header{}
	if reset != "" {
		h.Set("X-RateLimit-Reset", reset)
	}

	return answer{status: http.StatusUnprocessableEntity, header: h, file: "timeout.json"}
}

// A search asks one subreddit for one query in titles, reads the posts, and leaves out the 11 of the 25 recorded posts that
// were deleted or removed on Reddit.
func TestSearchPostsReadsPostsAndLeavesOutDeletedOnes(t *testing.T) {
	t.Parallel()

	c, r, _ := newClient(t, answer{status: http.StatusOK, file: "posts_search_homestay.json"})

	posts, err := c.SearchPosts(t.Context(), "VietNam", "homestay")
	require.NoError(t, err)
	require.Len(t, posts, 14)

	require.Len(t, r.requests, 1)
	assert.Equal(t, "/api/posts/search", r.requests[0].URL.Path)
	assert.Equal(t, "VietNam", r.requests[0].URL.Query().Get("subreddit"))
	assert.Equal(t, "homestay", r.requests[0].URL.Query().Get("title"))
	assert.Equal(t, "100", r.requests[0].URL.Query().Get("limit"))

	first := posts[0]
	assert.Equal(t, "t3_1xf540k", first.ID, "the two newer posts were deleted later and are left out")
	assert.Empty(t, first.ParentID)
	assert.True(t, strings.HasPrefix(first.Text, "Homestay recommendations in Bac Ha & Ban Lien"))
	assert.Equal(t,
		"https://www.reddit.com/r/VietNam/comments/1xf540k/homestay_recommendations_in_bac_ha_ban_lien/", first.Link)
	assert.Equal(t, time.Unix(1792941694, 0).UTC(), first.CreatedAt)

	for _, p := range posts {
		assert.NotContains(t, p.Text, "kept out of the recording", "a deleted post must not come back")
	}
}

// The comment tree is read whole and flattened, parents before their replies.
func TestCommentsFlattensTheTree(t *testing.T) {
	t.Parallel()

	c, r, _ := newClient(t, answer{status: http.StatusOK, file: "comments_tree_1vuiydb.json"})

	comments, err := c.Comments(t.Context(), "t3_1vuiydb")
	require.NoError(t, err)
	require.Len(t, comments, 16)

	assert.Equal(t, "t3_1vuiydb", r.requests[0].URL.Query().Get("link_id"))
	assert.Equal(t, "9999", r.requests[0].URL.Query().Get("limit"))

	assert.Equal(t, "t1_p51fyfo", comments[0].ID)
	assert.Equal(t, "t3_1vuiydb", comments[0].ParentID)
	assert.Equal(t, "t1_p52tvi9", comments[1].ID)
	assert.Equal(t, "t1_p51fyfo", comments[1].ParentID)
	assert.Equal(t,
		"https://www.reddit.com/r/VietNam/comments/1vuiydb/why_are_so_many_agoda_homestay_photos_aienhanced/p51fyfo/",
		comments[0].Link)

	seen := map[string]bool{"t3_1vuiydb": true}
	for _, cm := range comments {
		assert.True(t, seen[cm.ParentID], "%s comes after its parent %s", cm.ID, cm.ParentID)
		seen[cm.ID] = true
	}
}

// A removed comment is left out and its reply kept; a comment deleted after archiving is left out too.
func TestCommentsLeaveOutRemovedComments(t *testing.T) {
	t.Parallel()

	tree := `{"data":[
	 {"kind":"t1","data":{"id":"a","author":"author1","body":"[removed]","parent_id":"t3_p",
	  "removed_by_category":"moderator","created_utc":1,"permalink":"/r/x/comments/p/t/a/","_meta":null,
	  "replies":{"kind":"Listing","data":{"children":[
	   {"kind":"t1","data":{"id":"b","author":"author2","body":"still here","parent_id":"t1_a",
	    "created_utc":2,"permalink":"/r/x/comments/p/t/b/","replies":""}}]}}}},
	 {"kind":"t1","data":{"id":"c","author":"author3","body":"first text","parent_id":"t3_p",
	  "created_utc":3,"permalink":"/r/x/comments/p/t/c/","_meta":{"was_deleted_later":true},"replies":""}}]}`

	c, _, _ := newClient(t, answer{status: http.StatusOK, body: tree})

	comments, err := c.Comments(t.Context(), "t3_p")
	require.NoError(t, err)
	require.Len(t, comments, 1)
	assert.Equal(t, "t1_b", comments[0].ID)
	assert.Equal(t, "t1_a", comments[0].ParentID)
}

// Comments the API collapsed into a "more" node are reported, with the comments that were read.
func TestCommentsReportACollapsedTree(t *testing.T) {
	t.Parallel()

	tree := `{"data":[
	 {"kind":"t1","data":{"id":"a","author":"author1","body":"kept","parent_id":"t3_p",
	  "created_utc":1,"permalink":"/r/x/comments/p/t/a/","replies":""}},
	 {"kind":"more","data":{"count":2,"children":["b","c"]}}]}`

	c, _, _ := newClient(t, answer{status: http.StatusOK, body: tree})

	comments, err := c.Comments(t.Context(), "t3_p")
	require.ErrorIs(t, err, ErrIncomplete)
	require.ErrorContains(t, err, "2 comments")
	require.Len(t, comments, 1)
	assert.Equal(t, "t1_a", comments[0].ID)
}

// Gone reads posts and comments again by id and names those now deleted or removed; one missing from the archive is
// not counted as gone.
func TestGoneNamesDeletedPostsAndComments(t *testing.T) {
	t.Parallel()

	posts := `{"data":[
	 {"id":"a","author":"author1","selftext":"still here"},
	 {"id":"b","author":"[deleted]","selftext":"[deleted]"}]}`
	comments := `{"data":[
	 {"id":"c","author":"author2","body":"[removed]","removed_by_category":"moderator"}]}`

	c, r, _ := newClient(t, answer{status: http.StatusOK, body: posts}, answer{status: http.StatusOK, body: comments})

	gone, err := c.Gone(t.Context(), []string{"t3_a", "t3_b", "t3_missing", "t1_c"})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"t3_b": true, "t1_c": true}, gone)

	require.Len(t, r.requests, 2)
	assert.Equal(t, "/api/posts/ids", r.requests[0].URL.Path)
	assert.Equal(t, "t3_a,t3_b,t3_missing", r.requests[0].URL.Query().Get("ids"))
	assert.Equal(t, "/api/comments/ids", r.requests[1].URL.Path)
}

// A timeout answer is retried after the wait the server names in X-RateLimit-Reset.
func TestTimeoutIsRetriedAfterTheReset(t *testing.T) {
	t.Parallel()

	c, r, waits := newClient(t,
		timeoutAnswer("16"),
		answer{status: http.StatusOK, file: "posts_search_homestay.json"},
	)

	posts, err := c.SearchPosts(t.Context(), "VietNam", "homestay")
	require.NoError(t, err)
	assert.Len(t, posts, 14)
	assert.Len(t, r.requests, 2)
	assert.Equal(t, []time.Duration{16 * time.Second}, *waits)
}

// A rate limit with no reset time waits the default pause; a reset longer than a minute is capped.
func TestRateLimitWaits(t *testing.T) {
	t.Parallel()

	c, _, waits := newClient(t,
		answer{status: http.StatusTooManyRequests},
		answer{status: http.StatusTooManyRequests, header: http.Header{"X-Ratelimit-Reset": {"600"}}},
		answer{status: http.StatusOK, file: "comments_tree_1vuiydb.json"},
	)

	_, err := c.Comments(t.Context(), "t3_1vuiydb")
	require.NoError(t, err)
	assert.Equal(t, []time.Duration{defaultPause, maxPause}, *waits)
}

// After every attempt fails the error says Arctic Shift is busy, so the Run can show screen 07.
func TestGivesUpAfterEveryAttempt(t *testing.T) {
	t.Parallel()

	c, r, waits := newClient(t, timeoutAnswer("1"))

	_, err := c.SearchPosts(t.Context(), "VietNam", "homestay")
	require.ErrorIs(t, err, ErrUnavailable)
	assert.Len(t, r.requests, attempts)
	assert.Len(t, *waits, attempts-1)
}

// Any other error is returned at once, without retrying.
func TestOtherErrorsAreNotRetried(t *testing.T) {
	t.Parallel()

	c, r, _ := newClient(t, answer{
		status: http.StatusBadRequest,
		body:   `{"data":null,"error":"'removed_by_category' is not a valid field"}`,
	})

	_, err := c.SearchPosts(t.Context(), "VietNam", "homestay")
	require.ErrorContains(t, err, "is not a valid field")
	require.NotErrorIs(t, err, ErrUnavailable)
	assert.Len(t, r.requests, 1)
}

// A canceled Run stops waiting.
func TestCancelStopsTheWait(t *testing.T) {
	t.Parallel()

	r := &replay{t: t, answers: []answer{timeoutAnswer("30")}}
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)

	c := New(srv.Client(), srv.URL)

	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	_, err := c.SearchPosts(ctx, "VietNam", "homestay")
	require.ErrorIs(t, err, context.Canceled)
}
