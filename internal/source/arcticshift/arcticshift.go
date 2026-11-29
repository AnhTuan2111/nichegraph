// Package arcticshift reads Reddit posts and comments from Arctic Shift (issue #3), a free archive with an API that
// needs no account (https://github.com/ArthurHeitmann/arctic_shift/tree/master/api, read on 2026-11-29). It searches
// one subreddit at a time, reads a post's whole comment tree, waits out rate limits and timeouts, and leaves out
// anything deleted or removed on Reddit
// (docs/decisions/2026-11-29-keep-posts-while-their-topic-exists.md).
package arcticshift

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL is Arctic Shift's API.
const DefaultBaseURL = "https://arctic-shift.photon-reddit.com"

const (
	// searchLimit is the most posts one search returns (the API's limit, 1 to 100).
	searchLimit = 100
	// treeLimit asks for every comment of a post: "Something like 9999 returns all comments" (API README).
	treeLimit = 9999
	// attempts is how many times one request is sent before its error is returned.
	attempts = 4
	// defaultPause is waited after a timeout or a rate limit that names no reset time.
	defaultPause = 5 * time.Second
	// maxPause caps a wait the server asks for, so one answer cannot stall a Run for long.
	maxPause = time.Minute
	// maxBody caps how much of one answer is read; a whole comment tree of a busy post is a few megabytes.
	maxBody = 64 << 20
	// idsLimit is the most ids one lookup takes (API README, ID lookup: "Limit: 500").
	idsLimit = 500
)

// ErrUnavailable is returned when Arctic Shift still refuses after every attempt (rate limited or timed out).
var ErrUnavailable = errors.New("arctic shift is busy")

// ErrIncomplete is returned with the comments that were read when the tree still holds a "more" node: comments the API
// collapsed past the limit (API README, /api/comments/tree). The caller decides whether a partial thread is enough.
var ErrIncomplete = errors.New("comment tree is incomplete")

// Post is a post or a comment as NicheGraph keeps it (docs/glossary.md: a comment is a Post with a parent Post).
type Post struct {
	// ID is Reddit's full name: t3_ for a post, t1_ for a comment.
	ID string
	// ParentID is the full name of the post or comment this one answers; empty for a post.
	ParentID string
	Author   string
	// Text is a post's title and body, or a comment's body.
	Text      string
	Link      string
	CreatedAt time.Time
}

// Client calls Arctic Shift.
type Client struct {
	baseURL string
	http    *http.Client
	// wait sleeps for d unless ctx ends first; tests replace it so they do not sleep.
	wait func(ctx context.Context, d time.Duration) error
}

// New returns a client for the API at baseURL (DefaultBaseURL in the program, a test server in tests).
func New(httpClient *http.Client, baseURL string) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), http: httpClient, wait: sleep}
}

// SearchPosts returns the posts of one subreddit whose title matches query, newest first, without those deleted or
// removed. It searches titles, not bodies: on 2026-11-29 `query` (title and body) over all of r/VietNam timed out
// even after a long pause, while `title` answered in seconds, as it did in the research note of 2026-11-28; the API
// README advises a narrower filter when a query times out. A matching post's body and comments are still read.
func (c *Client) SearchPosts(ctx context.Context, subreddit, query string) ([]Post, error) {
	params := url.Values{}
	params.Set("subreddit", subreddit)
	params.Set("title", query)
	params.Set("limit", strconv.Itoa(searchLimit))

	var answer struct {
		Data []post `json:"data"`
	}

	if err := c.get(ctx, "/api/posts/search", params, &answer); err != nil {
		return nil, fmt.Errorf("searching r/%s for %q: %w", subreddit, query, err)
	}

	posts := make([]Post, 0, len(answer.Data))

	for _, p := range answer.Data {
		if p.gone() {
			continue
		}

		text := p.Title
		if p.Selftext != "" {
			text += "\n\n" + p.Selftext
		}

		posts = append(posts, Post{
			ID:        "t3_" + p.ID,
			Author:    p.Author,
			Text:      text,
			Link:      redditLink(p.Permalink),
			CreatedAt: time.Unix(p.CreatedUTC, 0).UTC(),
		})
	}

	return posts, nil
}

// Gone returns which of the given posts and comments (full names, t3_ or t1_) Reddit no longer shows, read again by id
// as the ADR on keeping Posts asks (decision 4). An id Arctic Shift does not return is not counted as gone: the archive
// may lack it, which says nothing about Reddit.
func (c *Client) Gone(ctx context.Context, ids []string) (map[string]bool, error) {
	gone := map[string]bool{}

	var posts, comments []string

	for _, id := range ids {
		switch {
		case strings.HasPrefix(id, "t3_"):
			posts = append(posts, id)
		case strings.HasPrefix(id, "t1_"):
			comments = append(comments, id)
		}
	}

	for start := 0; start < len(posts); start += idsLimit {
		batch := posts[start:min(start+idsLimit, len(posts))]

		var answer struct {
			Data []post `json:"data"`
		}

		if err := c.lookup(ctx, "/api/posts/ids", batch, &answer); err != nil {
			return nil, err
		}

		for _, p := range answer.Data {
			if p.gone() {
				gone["t3_"+p.ID] = true
			}
		}
	}

	for start := 0; start < len(comments); start += idsLimit {
		batch := comments[start:min(start+idsLimit, len(comments))]

		var answer struct {
			Data []comment `json:"data"`
		}

		if err := c.lookup(ctx, "/api/comments/ids", batch, &answer); err != nil {
			return nil, err
		}

		for _, cm := range answer.Data {
			if cm.gone() {
				gone["t1_"+cm.ID] = true
			}
		}
	}

	return gone, nil
}

func (c *Client) lookup(ctx context.Context, path string, ids []string, out any) error {
	params := url.Values{}
	params.Set("ids", strings.Join(ids, ","))

	if err := c.get(ctx, path, params, out); err != nil {
		return fmt.Errorf("looking up %d ids: %w", len(ids), err)
	}

	return nil
}

// Comments returns every comment under the post with full name postID, parents before their replies, without those
// deleted or removed. A reply to a removed comment is kept; its ParentID names the comment that was left out. If the
// API collapsed some comments, the rest are returned with an error wrapping ErrIncomplete.
func (c *Client) Comments(ctx context.Context, postID string) ([]Post, error) {
	params := url.Values{}
	params.Set("link_id", postID)
	params.Set("limit", strconv.Itoa(treeLimit))

	var answer struct {
		Data []thing `json:"data"`
	}

	if err := c.get(ctx, "/api/comments/tree", params, &answer); err != nil {
		return nil, fmt.Errorf("reading the comments of %s: %w", postID, err)
	}

	var (
		comments  []Post
		collapsed int
	)

	var walk func(things []thing)
	walk = func(things []thing) {
		for _, t := range things {
			// "more" stands for comments collapsed past the limit; with treeLimit none are expected, but a thread
			// longer than the limit would have them.
			if t.Kind == "more" {
				collapsed += len(t.Data.Children)

				continue
			}

			if t.Kind != "t1" {
				continue
			}

			if !t.Data.gone() {
				comments = append(comments, Post{
					ID:        "t1_" + t.Data.ID,
					ParentID:  t.Data.ParentID,
					Author:    t.Data.Author,
					Text:      t.Data.Body,
					Link:      redditLink(t.Data.Permalink),
					CreatedAt: time.Unix(t.Data.CreatedUTC, 0).UTC(),
				})
			}

			walk(t.Data.Replies.Data.Children)
		}
	}

	walk(answer.Data)

	if collapsed > 0 {
		return comments, fmt.Errorf("%w: %d comments of %s were collapsed", ErrIncomplete, collapsed, postID)
	}

	return comments, nil
}

// get sends one GET and decodes the answer's JSON into out. A rate limit (HTTP 429) or a timeout answer is retried
// after the wait the server names in X-RateLimit-Reset, as the API README asks, or after defaultPause; Arctic Shift
// answers a timeout with HTTP 422 and {"data":null,"error":"Timeout. Maybe slow down a bit"} (recorded 2026-11-29,
// testdata/timeout.json).
func (c *Client) get(ctx context.Context, path string, params url.Values, out any) error {
	target := c.baseURL + path + "?" + params.Encode()

	for attempt := 1; ; attempt++ {
		pause, err := c.try(ctx, target, out)
		if err == nil {
			return nil
		}

		if pause == 0 || attempt == attempts {
			return err
		}

		if err := c.wait(ctx, pause); err != nil {
			return fmt.Errorf("waiting to retry: %w", err)
		}
	}
}

// try sends the request once. It returns a non-zero pause when the request may be retried after it.
func (c *Client) try(ctx context.Context, target string, out any) (time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return 0, fmt.Errorf("building the request: %w", err)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("calling Arctic Shift: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return 0, fmt.Errorf("reading the answer: %w", err)
	}

	var envelope struct {
		Error string `json:"error"`
	}

	_ = json.Unmarshal(body, &envelope) // A body that is not JSON leaves Error empty; the status decides below.

	if resp.StatusCode == http.StatusTooManyRequests || isTimeout(envelope.Error) {
		return resetAfter(resp.Header), fmt.Errorf("%w: HTTP %d %s", ErrUnavailable, resp.StatusCode, envelope.Error)
	}

	if resp.StatusCode != http.StatusOK || envelope.Error != "" {
		return 0, fmt.Errorf("arctic shift answered HTTP %d: %s", resp.StatusCode, envelope.Error)
	}

	if err := json.Unmarshal(body, out); err != nil {
		return 0, fmt.Errorf("decoding the answer: %w", err)
	}

	return 0, nil
}

// isTimeout matches both timeout answers the API README and the recording show: "Timeout. Maybe slow down a bit"
// and "Query timed out".
func isTimeout(message string) bool {
	m := strings.ToLower(message)

	return strings.Contains(m, "timeout") || strings.Contains(m, "timed out")
}

// resetAfter reads X-RateLimit-Reset, the seconds until the limit resets.
func resetAfter(h http.Header) time.Duration {
	seconds, err := strconv.Atoi(h.Get("X-RateLimit-Reset"))
	if err != nil || seconds <= 0 {
		return defaultPause
	}

	return min(time.Duration(seconds)*time.Second, maxPause)
}

func redditLink(permalink string) string {
	return "https://www.reddit.com" + permalink
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-ctx.Done():
		return fmt.Errorf("waiting: %w", ctx.Err())
	case <-t.C:
		return nil
	}
}
