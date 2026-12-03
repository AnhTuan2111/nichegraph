// Package voz reads Voz (https://voz.vn), a XenForo 2.3 forum, logged out (issue #49, design in #48). It lists every
// thread from the sitemap robots.txt names, reads a thread's pages, and tells which threads are gone. It requests only
// paths robots.txt allows (/sitemap*.xml, /t/<id>/ and /t/<id>/page-<n>), and follows a redirect only to the same
// sitemap or thread on the same host, read on 2026-12-02
// (docs/research/2026-12-02-reading-voz.md). The selectors are those of forum-dl's XenForo extractor
// (forum_dl/extractors/xenforo.py), and so are its retries (forum_dl/session.py, forum_dl/options.py).
package voz

import (
	"context"
	"crypto/rand"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/text/unicode/norm"
)

// DefaultBaseURL is Voz.
const DefaultBaseURL = "https://voz.vn"

const (
	// MaxPages is the most pages read of one thread: page 1 and the last ones. Large threads run for years, and the
	// last pages hold the current answers: the 143-page air purifier thread starts in 2020 and its last 30 pages
	// cover 2025-06 to 2026-11 (research note of 2026-12-02).
	MaxPages = 10
	// parallel is how many requests may be in flight at once (issue #48, item 10).
	parallel = 4
	// attempts is how many times a request is sent before its error is returned: forum-dl's default of four retries.
	attempts = 4
	// firstWait is the longest first wait before a retry; it doubles on each retry and the wait is drawn at random up
	// to it, as forum-dl's wait_random_exponential with --retry-sleep 1 and --retry-sleep-multiplier 2.
	firstWait = time.Second
	// maxBody caps how much of one answer is read: a sitemap part is about 6.6 MB of XML, a thread page about 220 KB.
	maxBody = 32 << 20
	// maxRedirects is how many redirects one request follows, as net/http's default.
	maxRedirects = 10
)

// ErrGone is returned for a thread Voz answers 404 for: deleted, or hidden from a reader who is not logged in.
var ErrGone = errors.New("voz thread is gone")

// ErrUnavailable is returned when Voz still refuses or fails after every attempt.
var ErrUnavailable = errors.New("voz did not answer")

// Title is one thread the sitemap lists: its id and its title as the URL spells it, without diacritics, the words
// joined by spaces.
type Title struct {
	ThreadID int64
	Title    string
}

// Post is a post of a thread as NicheGraph keeps it (docs/glossary.md): the thread's first post, or a reply, whose
// parent is the post it quotes or else the first post.
type Post struct {
	// ID is "voz:<thread>:<post>".
	ID       string
	ParentID string
	Author   string
	Text     string
	Link     string
	// CreatedAt is when the post was written.
	CreatedAt time.Time
}

// Thread is what was read of one thread: its first post, then replies in page order.
type Thread struct {
	ID    int64
	Title string
	// Forum is the forum the thread is in, as the breadcrumbs name it, such as "Điểm báo".
	Forum string
	// Pages is how many pages the thread has, read or not.
	Pages int
	Posts []Post
}

// Client calls Voz.
type Client struct {
	baseURL   string
	http      *http.Client
	userAgent string
	// slots holds one token per request in flight.
	slots chan struct{}
	// wait sleeps for d unless ctx ends first; tests replace it so they do not sleep.
	wait func(ctx context.Context, d time.Duration) error
}

// New returns a client for the forum at baseURL (DefaultBaseURL in the program, a test server in tests). userAgent
// names the program, as forum-dl names itself.
func New(httpClient *http.Client, baseURL, userAgent string) *Client {
	client := *httpClient
	client.CheckRedirect = sameTarget

	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"), http: &client, userAgent: userAgent,
		slots: make(chan struct{}, parallel), wait: sleep,
	}
}

// sitemapRoute and threadRoute are the paths the client reads, all allowed to every agent by robots.txt (read on
// 2026-12-02): the sitemap index and its parts (letters, digits, "-" and "_" only, so nothing in a name can turn into a
// query or another path once requested), and a thread's pages, which Voz also writes with the thread's slug before its
// id (/t/<slug>.<id>/page-<n>); threadRoute captures the id and the page number.
var (
	sitemapRoute = regexp.MustCompile(`^/sitemap[\w-]*\.xml$`)
	threadRoute  = regexp.MustCompile(`^/t/(?:[^/]*\.)?(\d+)/(?:page-(\d+))?$`)
)

// pageOf is the page number in a threadRoute match: 1 when the path names no page, and 0, which no page has, when the
// number is too large to read (CodeRabbit on #50).
func pageOf(m []string) int {
	if m[2] == "" {
		return 1
	}

	n, err := strconv.Atoi(m[2])
	if err != nil {
		return 0
	}

	return n
}

// sameTarget lets a request follow a redirect only on the same host and to the same thing: a sitemap to the same
// sitemap, a thread's page to the same or an earlier page of the same thread, as Voz sends /t/<id>/ to
// /t/<slug>.<id>/ and a page past the last to the last. Any other redirect is not followed, and the request fails on
// it, so no request goes to a path robots.txt disallows, no part or thread is read in place of another, and a check of
// page 1 is answered by page 1 (CodeRabbit on #50).
func sameTarget(req *http.Request, via []*http.Request) error {
	from := via[0].URL
	if len(via) >= maxRedirects || req.URL.Scheme != from.Scheme || req.URL.Host != from.Host {
		return http.ErrUseLastResponse
	}

	if sitemapRoute.MatchString(from.Path) && req.URL.Path == from.Path {
		return nil
	}

	asked, to := threadRoute.FindStringSubmatch(from.Path), threadRoute.FindStringSubmatch(req.URL.Path)
	if asked != nil && to != nil && asked[1] == to[1] && pageOf(to) >= 1 && pageOf(to) <= pageOf(asked) {
		return nil
	}

	return http.ErrUseLastResponse
}

var threadURL = regexp.MustCompile(`/t/([^/]+)\.(\d+)/$`)

// Titles reads the sitemap index and then its parts from the part numbered from (0 for the first) to the last,
// calling each with every part's threads in turn; each is called at least once unless an error is returned. A Run
// builds its title index with from 0, and later reads only the last part it read before and any new one, since thread
// ids grow and new threads land at the end. A from past the last part reads the last part: the sitemap may have fewer
// parts than before, and its newest threads are in its last part (CodeRabbit on #50).
func (c *Client) Titles(ctx context.Context, from int, each func(part, parts int, titles []Title) error) error {
	body, _, err := c.get(ctx, "/sitemap.xml")
	if err != nil {
		return fmt.Errorf("reading the sitemap index: %w", err)
	}

	var index struct {
		Sitemaps []struct {
			Loc string `xml:"loc"`
		} `xml:"sitemap"`
	}

	if err := xml.Unmarshal(body, &index); err != nil {
		return fmt.Errorf("decoding the sitemap index: %w", err)
	}

	if len(index.Sitemaps) == 0 {
		return errors.New("the sitemap index lists no part")
	}

	for i := min(max(from, 0), len(index.Sitemaps)-1); i < len(index.Sitemaps); i++ {
		// The part is asked of the configured host: only its path is taken from the index, and only a sitemap path.
		loc, err := url.Parse(index.Sitemaps[i].Loc)
		if err != nil {
			return fmt.Errorf("reading sitemap part %d: %w", i+1, err)
		}

		if !sitemapRoute.MatchString(loc.Path) {
			return fmt.Errorf("reading sitemap part %d: %s is not a sitemap path", i+1, loc.Path)
		}

		body, _, err := c.get(ctx, loc.Path)
		if err != nil {
			return fmt.Errorf("reading sitemap part %d: %w", i+1, err)
		}

		var set struct {
			URLs []struct {
				Loc string `xml:"loc"`
			} `xml:"url"`
		}

		if err := xml.Unmarshal(body, &set); err != nil {
			return fmt.Errorf("decoding sitemap part %d: %w", i+1, err)
		}

		titles := make([]Title, 0, len(set.URLs))

		for _, u := range set.URLs {
			m := threadURL.FindStringSubmatch(u.Loc)
			if m == nil {
				continue // a forum or category page
			}

			id, err := strconv.ParseInt(m[2], 10, 64)
			if err != nil {
				continue
			}

			titles = append(titles, Title{ThreadID: id, Title: strings.ReplaceAll(m[1], "-", " ")})
		}

		if err := each(i, len(index.Sitemaps), titles); err != nil {
			return err
		}
	}

	return nil
}

// Thread reads a thread's page 1 and, when it has more pages, its last ones, MaxPages in all at most. It returns
// ErrGone for a thread that answers 404.
func (c *Client) Thread(ctx context.Context, id int64) (Thread, error) {
	first, err := c.page(ctx, id, 1)
	if err != nil {
		return Thread{}, err
	}

	t := Thread{ID: id, Title: first.title, Forum: first.forum, Pages: first.pages, Posts: first.posts}
	if len(t.Posts) == 0 || !first.opening {
		return Thread{}, fmt.Errorf("reading thread %d: no first post on page 1", id)
	}

	// The first post carries the thread's title, as a Reddit post carried its title: the question is often only
	// there ("Như tiêu đề", as the title says).
	opening := t.Posts[0].ID
	t.Posts[0].ParentID = ""
	t.Posts[0].Text = strings.TrimSpace(t.Title + "\n\n" + t.Posts[0].Text)

	seen := map[string]bool{}
	for _, p := range t.Posts {
		seen[p.ID] = true
	}

	for n := max(2, first.pages-MaxPages+2); n <= first.pages; n++ {
		p, err := c.page(ctx, id, n)
		if errors.Is(err, ErrGone) {
			// Page 1 was read, so the thread is there: a later page that answers 404 fails this read without
			// counting the thread as gone, and the next Run reads it again (CodeRabbit on #50).
			return Thread{}, fmt.Errorf("%w: thread %d page %d answered 404 after page 1 was read", ErrUnavailable, id, n)
		}

		if err != nil {
			return Thread{}, err
		}

		// A post read before is left out: a page past the last, after posts were deleted, redirects to the last one,
		// and a post approved meanwhile moves the ones after it a page on (CodeRabbit on #50).
		for _, post := range p.posts {
			if !seen[post.ID] {
				seen[post.ID] = true
				t.Posts = append(t.Posts, post)
			}
		}

		// Voz sent an earlier page than asked: the thread lost pages since page 1 was read, so none follows.
		if p.number < n {
			break
		}
	}

	// A reply that quotes no post of the thread answers the first post.
	for i := 1; i < len(t.Posts); i++ {
		if t.Posts[i].ParentID == "" || t.Posts[i].ParentID == t.Posts[i].ID {
			t.Posts[i].ParentID = opening
		}
	}

	return t, nil
}

// Gone returns which of the threads answer 404 now. A thread that fails otherwise fails the whole check, so a check
// is never taken as done when Voz did not answer (ADR on reading Voz, decision 4); so does a page that answers but holds
// no first post, which is not the thread (CodeRabbit on #50).
func (c *Client) Gone(ctx context.Context, ids []int64) (map[int64]bool, error) {
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		gone  = map[int64]bool{}
		first error
	)

	for _, id := range ids {
		wg.Add(1)

		go func() {
			defer wg.Done()

			p, err := c.page(ctx, id, 1)
			if err == nil && !p.opening {
				err = errors.New("page 1 holds no first post")
			}

			mu.Lock()
			defer mu.Unlock()

			switch {
			case errors.Is(err, ErrGone):
				gone[id] = true
			case err != nil && first == nil:
				first = fmt.Errorf("checking thread %d: %w", id, err)
			}
		}()
	}

	wg.Wait()

	if first != nil {
		return nil, first
	}

	return gone, nil
}

// page is one thread page as read.
type page struct {
	title string
	forum string
	pages int
	// number is the page Voz sent, which a redirect makes earlier than the one asked when the thread lost pages.
	number int
	posts  []Post
	// opening is true on page 1, whose first article is the thread's first post; it is kept even with no text.
	opening bool
}

func (c *Client) page(ctx context.Context, id int64, n int) (page, error) {
	body, final, err := c.get(ctx, threadPath(id, n))
	if err != nil {
		return page{}, fmt.Errorf("reading thread %d page %d: %w", id, n, err)
	}

	// Posts are linked to the page Voz sent, which a redirect may have changed (CodeRabbit on #50).
	sent := n
	if m := threadRoute.FindStringSubmatch(final); m != nil {
		sent = pageOf(m)
	}

	p, err := parse(strings.NewReader(string(body)), c.baseURL, id, sent)
	if err != nil {
		return page{}, fmt.Errorf("reading thread %d page %d: %w", id, n, err)
	}

	p.number = sent

	return p, nil
}

func threadPath(id int64, n int) string {
	if n <= 1 {
		return fmt.Sprintf("/t/%d/", id)
	}

	return fmt.Sprintf("/t/%d/page-%d", id, n)
}

// parse reads one thread page: its title without the prefix label, the forum, the number of pages, and the posts.
func parse(r io.Reader, baseURL string, threadID int64, n int) (page, error) {
	doc, err := goquery.NewDocumentFromReader(r)
	if err != nil {
		return page{}, fmt.Errorf("parsing the page: %w", err)
	}

	h1 := doc.Find("h1.p-title-value").First()
	h1.Find(".label, .label-append").Remove()

	crumbs := doc.Find("ul.p-breadcrumbs").First().Find("span[itemprop=name]")
	p := page{title: strings.TrimSpace(h1.Text()), forum: strings.TrimSpace(crumbs.Last().Text()), pages: 1}

	lastPage := strings.TrimSpace(doc.Find("ul.pageNav-main li.pageNav-page").Last().Text())
	if last, err := strconv.Atoi(lastPage); err == nil {
		p.pages = max(last, 1)
	}

	doc.Find("article.message--post").Each(func(i int, s *goquery.Selection) {
		postID := strings.TrimPrefix(s.AttrOr("data-content", ""), "post-")
		body := s.Find(".message-body .bbWrapper").First()

		if postID == "" || body.Length() == 0 {
			return
		}

		parent := ""
		if q := body.Find("blockquote.bbCodeBlock--quote[data-source]").First(); q.Length() > 0 {
			if quoted := strings.TrimSpace(strings.TrimPrefix(q.AttrOr("data-source", ""), "post:")); quoted != "" {
				parent = postKey(threadID, quoted)
			}
		}

		// Quotes repeat other posts, link previews and embedded thread cards (.embed) are another page's text, and
		// the rest is not the post's words. Shops embed their own sale threads this way (seen on 2026-12-02). A lazy
		// image repeats itself in a noscript element, which the HTML parser reads as text: 18% of the characters of
		// one Run's posts were image markup (2026-12-03).
		body.Find("blockquote, script, noscript, .bbCodeSpoiler-button, .bbCodeBlock--unfurl, .embed").Remove()

		text := clean(body)
		first := n == 1 && i == 0

		if text == "" && !first {
			return // an image alone, or a post of quotes only
		}

		p.opening = p.opening || first

		var created time.Time

		stamp := s.Find(".message-attribution-main time").AttrOr("data-timestamp", "")
		if ts, err := strconv.ParseInt(stamp, 10, 64); err == nil {
			created = time.Unix(ts, 0).UTC()
		}

		p.posts = append(p.posts, Post{
			ID: postKey(threadID, postID), ParentID: parent, Author: s.AttrOr("data-author", ""), Text: text,
			Link: postLink(baseURL, threadID, n, postID), CreatedAt: created,
		})
	})

	return p, nil
}

func postKey(threadID int64, postID string) string {
	return fmt.Sprintf("voz:%d:%s", threadID, postID)
}

func postLink(baseURL string, threadID int64, n int, postID string) string {
	return baseURL + threadPath(threadID, n) + "#post-" + postID
}

// footer matches what Voz's apps add at the end of a post: "via theNEXTvoz for iPhone", "Gửi từ <phone> bằng
// vozFApp", "Sent from <phone> via nextVOZ" (seen on 2026-12-02 in 72 of 703 posts).
var footer = regexp.MustCompile(`(?i)\s*(` +
	`via theNEXTvoz for \w+|Gửi từ .{1,80}? bằng vozFApp|Sent from .{1,80}? via nextVOZ` +
	`)\s*$`)

// clean is the text of a post: line breaks where the markup breaks lines, spaces collapsed, app footers removed.
func clean(s *goquery.Selection) string {
	var b strings.Builder

	var walk func(n *html.Node)

	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			b.WriteString(n.Data)

			return
		case html.ElementNode:
			if n.DataAtom == atom.Br {
				b.WriteByte('\n')

				return
			}

			block := isBlock(n.DataAtom)
			if block {
				b.WriteByte('\n')
			}

			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}

			if block {
				b.WriteByte('\n')
			}

			return
		case html.ErrorNode, html.DocumentNode, html.CommentNode, html.DoctypeNode, html.RawNode:
		}

		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}

	for _, n := range s.Nodes {
		walk(n)
	}

	var lines []string

	for line := range strings.SplitSeq(b.String(), "\n") {
		if l := strings.Join(strings.Fields(line), " "); l != "" {
			lines = append(lines, l)
		}
	}

	text := strings.Join(lines, "\n")

	for {
		trimmed := footer.ReplaceAllString(text, "")
		if trimmed == text {
			return strings.TrimSpace(text)
		}

		text = trimmed
	}
}

func isBlock(a atom.Atom) bool {
	switch a {
	case atom.Div, atom.P, atom.Li, atom.Ul, atom.Ol, atom.Table, atom.Tr, atom.H1, atom.H2, atom.H3, atom.H4,
		atom.Blockquote, atom.Pre:
		return true
	default:
		return false
	}
}

// Fold is how a title and a keyword are compared: lower case, no diacritics, "đ" as "d", anything but letters and
// digits as a space, the way Voz spells titles in its URLs ("Tư vấn laptop lập trình" is "tu van laptop lap trinh").
func Fold(s string) string {
	s = strings.ReplaceAll(strings.ToLower(s), "đ", "d")

	var b strings.Builder

	for _, r := range norm.NFD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
		default:
			b.WriteByte(' ')
		}
	}

	return strings.Join(strings.Fields(b.String()), " ")
}

// get sends the request up to attempts times and returns the body with the path that answered, after any redirect. It
// returns ErrGone for a 404 at once, and ErrUnavailable when Voz still refuses (403, 429, 5xx) or fails after every
// attempt.
func (c *Client) get(ctx context.Context, path string) ([]byte, string, error) {
	var last error

	for attempt := 1; attempt <= attempts; attempt++ {
		body, final, retry, err := c.try(ctx, path)
		if err == nil || !retry {
			return body, final, err
		}

		last = err

		if attempt == attempts {
			break
		}

		if err := c.wait(ctx, backoff(attempt)); err != nil {
			return nil, "", fmt.Errorf("waiting to retry: %w", err)
		}
	}

	return nil, "", fmt.Errorf("%w: %w", ErrUnavailable, last)
}

// try sends the request once and says whether a failure may be retried; it returns the path that answered.
func (c *Client) try(ctx context.Context, path string) ([]byte, string, bool, error) {
	select {
	case c.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, "", false, fmt.Errorf("waiting for a free slot: %w", ctx.Err())
	}

	defer func() { <-c.slots }()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, "", false, fmt.Errorf("building the request: %w", err)
	}

	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept-Language", "vi,en;q=0.8")

	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "", false, fmt.Errorf("calling Voz: %w", err)
		}

		return nil, "", true, fmt.Errorf("calling Voz: %w", err)
	}

	defer func() { _ = resp.Body.Close() }()

	// The status decides before the body is read, so a 404 whose body fails to arrive still says the thread is gone
	// (CodeRabbit on #50).
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, "", false, ErrGone
	case resp.StatusCode == http.StatusForbidden, resp.StatusCode == http.StatusTooManyRequests,
		resp.StatusCode >= http.StatusInternalServerError:
		return nil, "", true, fmt.Errorf("voz answered HTTP %d", resp.StatusCode)
	case resp.StatusCode >= http.StatusMultipleChoices && resp.StatusCode < http.StatusBadRequest:
		return nil, "", false, fmt.Errorf("voz redirected %s to %s, a redirect this client does not follow",
			path, resp.Header.Get("Location"))
	case resp.StatusCode != http.StatusOK:
		return nil, "", false, fmt.Errorf("voz answered HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, "", true, fmt.Errorf("reading the answer: %w", err)
	}

	return body, resp.Request.URL.Path, false, nil
}

// backoff is the wait before retry number attempt: at random up to firstWait doubled attempt-1 times.
func backoff(attempt int) time.Duration {
	ceiling := firstWait << (attempt - 1)

	n, err := rand.Int(rand.Reader, big.NewInt(int64(ceiling)))
	if err != nil {
		return ceiling
	}

	return time.Duration(n.Int64())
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
