package arcticshift

import (
	"encoding/json"
	"fmt"
)

// The fields of Arctic Shift's answers that NicheGraph reads. They are Reddit's own fields, plus _meta, Arctic
// Shift's notes on what it saw when it read an item again.

type post struct {
	ID                string  `json:"id"`
	Author            string  `json:"author"`
	Title             string  `json:"title"`
	Selftext          string  `json:"selftext"`
	Permalink         string  `json:"permalink"`
	CreatedUTC        int64   `json:"created_utc"`
	RemovedByCategory *string `json:"removed_by_category"`
	Meta              meta    `json:"_meta"`
}

type comment struct {
	ID                string  `json:"id"`
	Author            string  `json:"author"`
	Body              string  `json:"body"`
	Permalink         string  `json:"permalink"`
	CreatedUTC        int64   `json:"created_utc"`
	ParentID          string  `json:"parent_id"`
	RemovedByCategory *string `json:"removed_by_category"`
	Meta              meta    `json:"_meta"`
	Replies           listing `json:"replies"`
	// Children is set on a "more" node only: the ids of the comments collapsed into it.
	Children []string `json:"children"`
}

// thing is one node of a comment tree: kind "t1" for a comment, "more" for comments collapsed past the limit.
type thing struct {
	Kind string  `json:"kind"`
	Data comment `json:"data"`
}

// listing is a comment's replies. Reddit sends an empty string, not an object, when there are none.
type listing struct {
	Data struct {
		Children []thing `json:"children"`
	} `json:"data"`
}

// UnmarshalJSON accepts the empty string Reddit sends for "no replies".
func (l *listing) UnmarshalJSON(b []byte) error {
	if string(b) == `""` || string(b) == "null" {
		return nil
	}

	type plain listing

	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return fmt.Errorf("decoding replies: %w", err)
	}

	*l = listing(p)

	return nil
}

// meta holds the _meta fields seen on 2026-11-29. was_deleted_later marks an item Arctic Shift archived and later
// saw deleted or removed on Reddit, while it still keeps the first text.
type meta struct {
	WasDeletedLater bool `json:"was_deleted_later"`
}

// gone says whether Reddit no longer shows the post: deleted by its author, removed by a moderator or by Reddit, or
// deleted after Arctic Shift archived it.
func (p post) gone() bool {
	return removed(p.Author, p.Selftext, p.RemovedByCategory, p.Meta)
}

func (c comment) gone() bool {
	return removed(c.Author, c.Body, c.RemovedByCategory, c.Meta)
}

func removed(author, text string, removedBy *string, m meta) bool {
	return author == "[deleted]" || text == "[deleted]" || text == "[removed]" || removedBy != nil || m.WasDeletedLater
}
