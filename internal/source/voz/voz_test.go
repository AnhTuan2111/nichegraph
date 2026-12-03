package voz

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The pages below are written for the tests in the markup Voz served on 2026-12-02 (XenForo 2.3), with the parts the
// client reads: breadcrumbs, the title with its prefix label, the page navigation, and the post articles.

type testPost struct {
	id, author, body string
	at               int64
}

func threadPage(title, forum string, pages int, posts ...testPost) string {
	var b strings.Builder

	crumbs := `<ul class="p-breadcrumbs"><li><a href="/"><span itemprop="name">Diễn đàn</span></a></li>` +
		`<li><a href="/#khu"><span itemprop="name">Khu vui chơi giải trí</span></a></li>` +
		`<li><a href="/f/x.1/"><span itemprop="name">` + html.EscapeString(forum) + `</span></a></li></ul>`

	b.WriteString(`<!DOCTYPE html><html id="XF" data-xf="2.3"><head><title>t</title></head><body>`)
	b.WriteString(crumbs)
	b.WriteString(`<h1 class="p-title-value"><span class="label label--accent">thảo luận</span>` +
		`<span class="label-append">&nbsp;</span>` + html.EscapeString(title) + `</h1>`)

	if pages > 1 {
		b.WriteString(`<ul class="pageNav-main">`)

		for i := 1; i <= pages; i++ {
			fmt.Fprintf(&b, `<li class="pageNav-page"><a href="/t/x/page-%d">%d</a></li>`, i, i)
		}

		b.WriteString(`</ul>`)
	}

	for _, p := range posts {
		fmt.Fprintf(&b, `<article class="message message--post js-post" data-author="%s" data-content="post-%s">`+
			`<div class="message-inner"><header class="message-attribution"><ul class="message-attribution-main">`+
			`<li><a href="#"><time class="u-dt" data-timestamp="%d">x</time></a></li></ul></header>`+
			`<div class="message-body js-selectToQuote"><div class="bbWrapper">%s</div></div>`+
			`<footer class="message-footer"><div class="reactionsBar"></div></footer></div></article>`,
			p.author, p.id, p.at, p.body)
	}

	b.WriteString(crumbs) // Voz repeats the breadcrumbs at the bottom of the page.
	b.WriteString(`</body></html>`)

	return b.String()
}

// server serves pages by path and records what was asked; a path it does not know answers 404.
type server struct {
	mu       sync.Mutex
	pages    map[string]string
	status   map[string][]int  // statuses to answer before the page, in order
	redirect map[string]string // where a path is moved to
	broken   map[string]bool   // paths that answer 404 with a body cut short
	asked    []string
	agents   []string
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.asked = append(s.asked, r.URL.Path)
	s.agents = append(s.agents, r.UserAgent())

	if to, ok := s.redirect[r.URL.Path]; ok {
		http.Redirect(w, r, to, http.StatusMovedPermanently)

		return
	}

	if s.broken[r.URL.Path] {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("short"))

		return
	}

	if codes := s.status[r.URL.Path]; len(codes) > 0 {
		s.status[r.URL.Path] = codes[1:]
		w.WriteHeader(codes[0])

		return
	}

	page, ok := s.pages[r.URL.Path]
	if !ok {
		http.NotFound(w, r)

		return
	}

	_, _ = w.Write([]byte(page))
}

func newClient(t *testing.T, s *server) (*Client, *[]time.Duration) {
	t.Helper()

	ts := httptest.NewServer(s)
	t.Cleanup(ts.Close)

	waits := &[]time.Duration{}
	c := New(ts.Client(), ts.URL, "NicheGraph/test")
	c.wait = func(_ context.Context, d time.Duration) error {
		*waits = append(*waits, d)

		return nil
	}

	return c, waits
}

func TestTitlesReadsEveryPartOrTheLastOnes(t *testing.T) {
	t.Parallel()

	s := &server{pages: map[string]string{
		// The index names its parts on Voz's own host; the client asks the host it was given for their paths.
		"/sitemap.xml": `<?xml version="1.0" encoding="UTF-8"?><sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` +
			`<sitemap><loc>https://voz.vn/sitemap-1.xml</loc><lastmod>2026-12-02T05:39:28+00:00</lastmod></sitemap>` +
			`<sitemap><loc>https://voz.vn/sitemap-2.xml</loc><lastmod>2026-12-02T05:39:28+00:00</lastmod></sitemap>` +
			`</sitemapindex>`,
		"/sitemap-1.xml": `<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` +
			`<url><loc>https://voz.vn/</loc></url><url><loc>https://voz.vn/f/diem-bao.33/</loc></url>` +
			`<url><loc>https://voz.vn/t/xin-dia-chi-homestay-dep-o-tam-dao.656950/</loc></url>` +
			`<url><loc>https://voz.vn/t/kinh-nghiem-di-tam-dao.175933/</loc></url></urlset>`,
		"/sitemap-2.xml": `<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` +
			`<url><loc>https://voz.vn/t/laptop-lap-trinh-15tr.874570/</loc></url></urlset>`,
	}}
	c, _ := newClient(t, s)

	type got struct {
		part, parts int
		titles      []Title
	}

	var all []got

	require.NoError(t, c.Titles(t.Context(), 0, func(part, parts int, titles []Title) error {
		all = append(all, got{part, parts, titles})

		return nil
	}))

	require.Len(t, all, 2)
	assert.Equal(t, got{0, 2, []Title{
		{ThreadID: 656950, Title: "xin dia chi homestay dep o tam dao"},
		{ThreadID: 175933, Title: "kinh nghiem di tam dao"},
	}}, all[0])
	assert.Equal(t, got{1, 2, []Title{{ThreadID: 874570, Title: "laptop lap trinh 15tr"}}}, all[1])

	all = nil
	require.NoError(t, c.Titles(t.Context(), 1, func(part, parts int, titles []Title) error {
		all = append(all, got{part, parts, titles})

		return nil
	}))

	require.Len(t, all, 1)
	assert.Equal(t, 1, all[0].part)
	assert.Equal(t, []string{
		"/sitemap.xml", "/sitemap-1.xml", "/sitemap-2.xml", "/sitemap.xml", "/sitemap-2.xml",
	}, s.asked)
	assert.Equal(t, "NicheGraph/test", s.agents[0])

	// The sitemap now has fewer parts than the Run read before: its last part is read (CodeRabbit on #50).
	all = nil
	require.NoError(t, c.Titles(t.Context(), 16, func(part, parts int, titles []Title) error {
		all = append(all, got{part, parts, titles})

		return nil
	}))

	require.Len(t, all, 1)
	assert.Equal(t, got{1, 2, []Title{{ThreadID: 874570, Title: "laptop lap trinh 15tr"}}}, all[0])
}

// A sitemap index that names something other than a sitemap is refused before anything is asked for it.
func TestTitlesAsksOnlyForSitemaps(t *testing.T) {
	t.Parallel()

	// A path that is not a sitemap, and one whose encoded "?" would turn the rest into a query once requested
	// (CodeRabbit on #50).
	for loc, path := range map[string]string{
		"https://voz.vn/search/?q=x":     "/search/",
		"https://voz.vn/sitemap%3Fq.xml": "/sitemap?q.xml",
	} {
		s := &server{pages: map[string]string{
			"/sitemap.xml": `<?xml version="1.0" encoding="UTF-8"?><sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` +
				`<sitemap><loc>` + loc + `</loc></sitemap></sitemapindex>`,
		}}
		c, _ := newClient(t, s)

		err := c.Titles(t.Context(), 0, func(int, int, []Title) error { return nil })
		require.ErrorContains(t, err, path+" is not a sitemap path", loc)
		assert.Equal(t, []string{"/sitemap.xml"}, s.asked, loc)
	}
}

// A sitemap part that redirects to another part is not read in its place (CodeRabbit on #50).
func TestTitlesRefusesARedirectToAnotherPart(t *testing.T) {
	t.Parallel()

	s := &server{
		pages: map[string]string{
			"/sitemap.xml": `<?xml version="1.0" encoding="UTF-8"?><sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` +
				`<sitemap><loc>https://voz.vn/sitemap-1.xml</loc></sitemap>` +
				`<sitemap><loc>https://voz.vn/sitemap-2.xml</loc></sitemap></sitemapindex>`,
			"/sitemap-2.xml": `<?xml version="1.0" encoding="UTF-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` +
				`<url><loc>https://voz.vn/t/laptop-lap-trinh-15tr.874570/</loc></url></urlset>`,
		},
		redirect: map[string]string{"/sitemap-1.xml": "/sitemap-2.xml"},
	}
	c, _ := newClient(t, s)

	err := c.Titles(t.Context(), 0, func(int, int, []Title) error { return nil })
	require.ErrorContains(t, err, "a redirect this client does not follow")
	assert.Equal(t, []string{"/sitemap.xml", "/sitemap-1.xml"}, s.asked)
}

// A redirect is followed only to a page of the same thread on the same host; anywhere else the read fails without
// asking for it, and a check does not count such a thread as gone (CodeRabbit on #50).
func TestRedirectsStayOnTheSameThread(t *testing.T) {
	t.Parallel()

	s := &server{
		pages: map[string]string{
			"/t/tu-van-laptop.5/": threadPage("Tư vấn laptop", "Tư vấn cấu hình", 1, testPost{"1", "a", "ThinkPad", 1}),
			"/t/khac.8/":          threadPage("Khác", "Điểm báo", 1, testPost{"9", "b", "tin", 1}),
		},
		redirect: map[string]string{
			"/t/5/":  "/t/tu-van-laptop.5/",
			"/t/6/":  "/search/?q=laptop",
			"/t/7/":  "/t/khac.8/",
			"/t/9/":  "http://example.invalid/t/9/",
			"/t/15/": "/t/15/page-2",                    // page 1 answered by a later page (CodeRabbit on #50)
			"/t/17/": "/t/17/page-0",                    // a page number Voz never writes
			"/t/19/": "/t/19/page-99999999999999999999", // too large to read as a number
		},
	}
	c, _ := newClient(t, s)

	th, err := c.Thread(t.Context(), 5)
	require.NoError(t, err, "Voz writes the slug before the id")
	assert.Equal(t, "voz:5:1", th.Posts[0].ID)

	for _, id := range []int64{6, 7, 9, 15, 17, 19} {
		_, err := c.Thread(t.Context(), id)
		require.ErrorContains(t, err, "a redirect this client does not follow", "thread %d", id)
	}

	for _, id := range []int64{7, 15} {
		_, err = c.Gone(t.Context(), []int64{id})
		require.Error(t, err, "thread %d", id)
	}

	assert.NotContains(t, s.asked, "/search/")
	assert.NotContains(t, s.asked, "/t/khac.8/")
	assert.NotContains(t, s.asked, "/t/15/page-2")
}

// A page past the last redirects to the last one, which was read already: its posts are not added again.
func TestThreadSkipsPostsReadBefore(t *testing.T) {
	t.Parallel()

	s := &server{
		pages: map[string]string{
			"/t/11/":       threadPage("Laptop sinh viên", "Tư vấn cấu hình", 3, testPost{"1", "a", "hỏi", 1}),
			"/t/11/page-2": threadPage("Laptop sinh viên", "Tư vấn cấu hình", 2, testPost{"2", "b", "trả lời", 2}),
		},
		redirect: map[string]string{"/t/11/page-3": "/t/11/page-2"},
	}
	c, _ := newClient(t, s)

	th, err := c.Thread(t.Context(), 11)
	require.NoError(t, err)

	ids := make([]string, 0, len(th.Posts))
	for _, p := range th.Posts {
		ids = append(ids, p.ID)
	}

	assert.Equal(t, []string{"voz:11:1", "voz:11:2"}, ids)
}

// A page that answers 200 without the thread's first post is not the thread, so the check fails instead of counting it
// as there (CodeRabbit on #50).
func TestGoneNeedsTheThreadsFirstPost(t *testing.T) {
	t.Parallel()

	s := &server{pages: map[string]string{"/t/13/": `<!DOCTYPE html><html><body>Diễn đàn đang bảo trì</body></html>`}}
	c, _ := newClient(t, s)

	_, err := c.Gone(t.Context(), []int64{13})
	require.ErrorContains(t, err, "page 1 holds no first post")
}

// A thread that lost pages after page 1 was read answers a later page with an earlier one: its posts are linked to the
// page Voz sent, and no page after it is asked for (CodeRabbit on #50).
func TestThreadLinksPostsToThePageVozSent(t *testing.T) {
	t.Parallel()

	s := &server{
		pages: map[string]string{
			"/t/16/":       threadPage("Laptop sinh viên", "Tư vấn cấu hình", 11, testPost{"1", "a", "hỏi", 1}),
			"/t/16/page-2": threadPage("Laptop sinh viên", "Tư vấn cấu hình", 2, testPost{"22", "b", "trả lời", 2}),
		},
		redirect: map[string]string{"/t/16/page-3": "/t/16/page-2"},
	}
	c, _ := newClient(t, s)

	th, err := c.Thread(t.Context(), 16)
	require.NoError(t, err)
	require.Len(t, th.Posts, 2)
	assert.True(t, strings.HasSuffix(th.Posts[1].Link, "/t/16/page-2#post-22"), th.Posts[1].Link)
	assert.Equal(t, []string{"/t/16/", "/t/16/page-3", "/t/16/page-2"}, s.asked)
}

// A later page that answers 404 after page 1 was read fails the read without making the thread gone, so it is neither
// skipped as deleted nor taken out of the title index (CodeRabbit on #50).
func TestThreadWithAMissingLaterPageIsNotGone(t *testing.T) {
	t.Parallel()

	s := &server{pages: map[string]string{
		"/t/18/": threadPage("Laptop sinh viên", "Tư vấn cấu hình", 2, testPost{"1", "a", "hỏi", 1}),
	}}
	c, _ := newClient(t, s)

	_, err := c.Thread(t.Context(), 18)
	require.ErrorIs(t, err, ErrUnavailable)
	require.NotErrorIs(t, err, ErrGone)
}

// A 404 is a gone thread even when its body breaks off: the status decides before the body is read.
func TestGoneWhenTheBodyOfA404BreaksOff(t *testing.T) {
	t.Parallel()

	s := &server{broken: map[string]bool{"/t/12/": true}}
	c, waits := newClient(t, s)

	gone, err := c.Gone(t.Context(), []int64{12})
	require.NoError(t, err)
	assert.Equal(t, map[int64]bool{12: true}, gone)
	assert.Empty(t, *waits, "not retried")
}

func TestThreadReadsPostsRepliesAndTheirParents(t *testing.T) {
	t.Parallel()

	page1 := threadPage("Xin địa chỉ Homestay đẹp ở Tam Đảo", "Ẩm thực & Du lịch", 2,
		testPost{"11", "an", `Như tiêu đề<br>các bác cho e xin ít review homestay ở Tam Đảo<br><br>` +
			`<br>Gửi từ Xiaomi MI 8 SE bằng vozFApp`, 1667260800},
		testPost{"12", "binh", `<blockquote class="bbCodeBlock bbCodeBlock--expandable bbCodeBlock--quote" ` +
			`data-quote="an" data-source="post: 11"><div class="bbCodeBlock-content">Như tiêu đề</div></blockquote>` +
			`Tam Đảo giờ như công trường, đi Ba Vì đi bác via theNEXTvoz for iPhone`, 1667264400},
		// Voz loads images lazily, with the image again in a noscript element (seen on 2026-12-03).
		testPost{"13", "chi", lazyImage("x.png"), 1667268000},
		testPost{"14", "dung", `Ở chỗ cầu Mây 500k` + lazyImage("y.png") +
			`<div class="bbCodeBlock bbCodeBlock--unfurl" data-url="http://bit.ly/x">` +
			`<div class="contentRow-main">Shop ABC - giá tốt</div></div>` +
			`<div class="embed fauxBlockLink"><div class="embed-container contentRow">TQ Chủ đề 'Laptop order'</div></div>`,
			1667271600},
	)
	page2 := threadPage("Xin địa chỉ Homestay đẹp ở Tam Đảo", "Ẩm thực & Du lịch", 2,
		testPost{"21", "an", `<blockquote class="bbCodeBlock bbCodeBlock--quote" data-source="post: 14">x</blockquote>` +
			`cảm ơn bác, có số không ạ`, 1667275200},
	)

	s := &server{pages: map[string]string{"/t/656950/": page1, "/t/656950/page-2": page2}}
	c, _ := newClient(t, s)

	th, err := c.Thread(t.Context(), 656950)
	require.NoError(t, err)

	assert.Equal(t, "Xin địa chỉ Homestay đẹp ở Tam Đảo", th.Title)
	assert.Equal(t, "Ẩm thực & Du lịch", th.Forum)
	assert.Equal(t, 2, th.Pages)

	require.Len(t, th.Posts, 4, "the image-only reply is skipped")

	first := th.Posts[0]
	assert.Equal(t, "voz:656950:11", first.ID)
	assert.Empty(t, first.ParentID)
	assert.Equal(t, "an", first.Author)
	assert.Equal(t, "Xin địa chỉ Homestay đẹp ở Tam Đảo\n\nNhư tiêu đề\ncác bác cho e xin ít review homestay ở Tam Đảo",
		first.Text, "the title heads the first post, the app footer is gone")
	assert.Equal(t, time.Unix(1667260800, 0).UTC(), first.CreatedAt)
	assert.True(t, strings.HasSuffix(first.Link, "/t/656950/#post-11"), first.Link)

	quoting := th.Posts[1]
	assert.Equal(t, "voz:656950:11", quoting.ParentID, "a reply's parent is the post it quotes")
	assert.Equal(t, "Tam Đảo giờ như công trường, đi Ba Vì đi bác", quoting.Text, "the quote and footer are gone")

	plain := th.Posts[2]
	assert.Equal(t, "voz:656950:14", plain.ID)
	assert.Equal(t, "voz:656950:11", plain.ParentID, "a reply that quotes nothing answers the first post")
	assert.Equal(t, "Ở chỗ cầu Mây 500k", plain.Text, "the link preview and the embedded thread are gone")

	later := th.Posts[3]
	assert.Equal(t, "voz:656950:14", later.ParentID)
	assert.True(t, strings.HasSuffix(later.Link, "/t/656950/page-2#post-21"), later.Link)
}

func TestThreadReadsPageOneAndTheLastPages(t *testing.T) {
	t.Parallel()

	s := &server{pages: map[string]string{}}
	for n := 1; n <= 15; n++ {
		path := "/t/12109/"
		if n > 1 {
			path = fmt.Sprintf("/t/12109/page-%d", n)
		}

		s.pages[path] = threadPage("Tư vấn mua máy lọc không khí", "Đồ điện tử & Thiết bị gia dụng", 15,
			testPost{fmt.Sprint(n * 10), "a", fmt.Sprintf("trang %d", n), int64(n)})
	}

	c, _ := newClient(t, s)

	th, err := c.Thread(t.Context(), 12109)
	require.NoError(t, err)

	assert.Equal(t, []string{"/t/12109/", "/t/12109/page-7", "/t/12109/page-8", "/t/12109/page-9",
		"/t/12109/page-10", "/t/12109/page-11", "/t/12109/page-12", "/t/12109/page-13", "/t/12109/page-14",
		"/t/12109/page-15"}, s.asked)
	assert.Len(t, th.Posts, MaxPages)
}

func TestGoneRetriesAndGivesUp(t *testing.T) {
	t.Parallel()

	s := &server{
		pages:  map[string]string{"/t/6/": threadPage("x", "f", 1, testPost{"1", "a", "b", 1})},
		status: map[string][]int{"/t/6/": {http.StatusServiceUnavailable, http.StatusTooManyRequests}},
	}
	c, waits := newClient(t, s)

	gone, err := c.Gone(t.Context(), []int64{5, 6})
	require.NoError(t, err)
	assert.Equal(t, map[int64]bool{5: true}, gone, "404 is gone, a thread that answers after two retries is not")
	assert.Len(t, *waits, 2)

	_, err = c.Thread(t.Context(), 5)
	require.ErrorIs(t, err, ErrGone)

	s.mu.Lock()
	s.status["/t/7/"] = []int{500, 500, 500, 500}
	s.mu.Unlock()

	_, err = c.Gone(t.Context(), []int64{7})
	require.ErrorIs(t, err, ErrUnavailable, "a thread that never answers fails the check instead of counting as there")
}

func TestFold(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"Tư vấn laptop lập trình 20tr":           "tu van laptop lap trinh 20tr",
		"Đà Nẵng nên ở khu nào?":                 "da nang nen o khu nao",
		"phở Hà Nội":                             "pho ha noi",
		"Grab/Be, Xanh-SM":                       "grab be xanh sm",
		"  XR150  hay  CRF150 ":                  "xr150 hay crf150",
		"Homestay nào ở Tam Đảo rẻ mà được khen": "homestay nao o tam dao re ma duoc khen",
	} {
		assert.Equal(t, want, Fold(in), in)
	}
}

// lazyImage is an image as Voz writes it in a post: a placeholder the page's script swaps for the image, and the image
// itself in a noscript element for readers without scripts.
func lazyImage(src string) string {
	return `<div class="bbImageWrapper js-lbImage" data-src="` + src + `"><img src="data:image/svg+xml;charset=utf-8,x" ` +
		`data-src="` + src + `" class="bbImage lazyload" alt="a.jpg" /><noscript><img src="` + src +
		`" class="bbImage" alt="a.jpg" /></noscript></div>`
}
