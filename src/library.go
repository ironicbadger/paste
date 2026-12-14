package main

import (
	"bytes"
	"net/http"
	"time"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// Opening a paste as its owner never consumes a one-time link.
func (a *app) libraryItem(w http.ResponseWriter, r *http.Request, sub, id string) {
	p, err := scan(a.db.QueryRowContext(r.Context(), "SELECT "+fields+" FROM paste WHERE id=? AND "+owned, id, a.issuer, sub, time.Now().Unix()))
	if err != nil {
		dbError(w, err)
		return
	}
	send(w, p)
}

// The palette asks for metadata. Keep the original full response available
// to existing clients and only scan bodies for an explicit search.
func (a *app) library(w http.ResponseWriter, r *http.Request, sub string, summary bool, query string, includeSingle bool) {
	columns := fields
	if summary && query == "" {
		columns = "id,title,'' AS body,lang,created,expires,burn,revision"
	}
	rows, err := a.db.QueryContext(r.Context(), "SELECT "+columns+" FROM paste WHERE "+owned+" ORDER BY created DESC,rowid DESC", a.issuer, sub, time.Now().Unix())
	if err != nil {
		fail(w, 500)
		return
	}
	defer rows.Close()

	matches := pasteMatcher(query)
	list := []Paste{}
	var single string
	for rows.Next() {
		p, err := scan(rows)
		if err != nil {
			fail(w, 500)
			return
		}
		if matches != nil && !matches(p) {
			continue
		}
		if summary {
			// One small, ordinary match can open immediately. One-time pastes
			// always require a fresh read because the link may have been used.
			if includeSingle && len(list) == 0 && !p.Burn && len(p.Body) <= 32<<10 {
				single = p.Body
			}
			p.Body = ""
		}
		list = append(list, p)
	}
	if rows.Err() != nil {
		fail(w, 500)
		return
	}
	if len(list) == 1 && summary {
		list[0].Body = single
	}
	send(w, list)
}

// Match (title + " " + body).toLowerCase(). Reuse one scratch buffer per
// request for ASCII code. Delegate Unicode casing to x/text, including final
// sigma and dotted I, which simple rune-by-rune casing cannot reproduce.
func pasteMatcher(query string) func(Paste) bool {
	if query == "" {
		return nil
	}
	lower := cases.Lower(language.Und)
	term := []byte(lower.String(query))
	var buf []byte
	return func(p Paste) bool {
		buf = append(buf[:0], p.Title...)
		buf = append(buf, ' ')
		buf = append(buf, p.Body...)
		for i, b := range buf {
			if b >= utf8.RuneSelf {
				return bytes.Contains(lower.Bytes(buf), term)
			}
			if b >= 'A' && b <= 'Z' {
				buf[i] = b + 'a' - 'A'
			}
		}
		return bytes.Contains(buf, term)
	}
}
