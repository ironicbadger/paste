package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

type Paste struct {
	ID, Title        string
	Body             string `json:",omitempty"`
	Lang             string
	Created, Expires int64
	Burn             bool
	Revision         int64
}

const owned = "issuer=? AND owner=? AND (expires=0 OR expires>?)"
const fields = "id,title,body,lang,created,expires,burn,revision"

func scan(row interface{ Scan(...any) error }) (p Paste, err error) {
	err = row.Scan(&p.ID, &p.Title, &p.Body, &p.Lang, &p.Created, &p.Expires, &p.Burn, &p.Revision)
	return
}

type pasteRequest struct {
	ID, Title, Body, Lang, Query string
	TTL                          int64
	Burn                         bool
	Revision                     *int64
	RequestID                    string
	IncludeSingle                bool
}

// The revision check is optional for clients predating optimistic edits.
const versioned = owned + " AND (? IS NULL OR revision=?)"

func (a *app) deletePaste(w http.ResponseWriter, r *http.Request, sub string, in pasteRequest) {
	var id string
	err := a.db.QueryRowContext(r.Context(), "DELETE FROM paste WHERE id=? AND "+versioned+" RETURNING id",
		in.ID, a.issuer, sub, time.Now().Unix(), in.Revision, in.Revision).Scan(&id)
	if err != nil {
		a.writeError(w, r, sub, in, err)
		return
	}
	w.WriteHeader(204)
}

func (a *app) save(w http.ResponseWriter, r *http.Request, sub string, in pasteRequest) {
	switch {
	case len(in.Body) > 256*1024:
		fail(w, 413)
		return
	case in.Body == "":
		http.Error(w, "Enter some text first.", 400)
		return
	case strings.ContainsRune(in.Body, 0) || strings.ContainsRune(in.Title, 0):
		http.Error(w, "Remove null characters from the paste before saving.", 400)
		return
	case utf8.RuneCountInString(in.Title) > 100:
		http.Error(w, "Shorten the title to 100 characters or fewer.", 400)
		return
	case len(in.Lang) > 64 || strings.ContainsRune(in.Lang, 0):
		http.Error(w, "Choose a language from the language picker.", 400)
		return
	case len(in.RequestID) > 128 || strings.ContainsRune(in.RequestID, 0):
		fail(w, 400)
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		in.Title = "Untitled"
	}
	now := time.Now().Unix()
	var expires int64
	switch in.TTL {
	case 0:
	case 3600, 86400, 604800, 2592000:
		expires = now + in.TTL
	case -1:
		if in.ID == "" {
			http.Error(w, "Choose an expiry for the new paste. Only saved pastes can keep an existing expiry.", 400)
			return
		}
	default:
		http.Error(w, "Choose a listed expiry period or Never.", 400)
		return
	}

	p, err := a.submit(r.Context(), sub, in, now, expires)
	if err != nil {
		a.writeError(w, r, sub, in, err)
		return
	}
	send(w, p)
}

var errDuplicate = errors.New("submission already used")

// Save the receipt in the same transaction as the paste. It stores no text.
func (a *app) submit(ctx context.Context, sub string, in pasteRequest, now, expires int64) (Paste, error) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return Paste{}, err
	}
	defer tx.Rollback()
	if in.RequestID != "" {
		p, err := a.replay(ctx, tx, sub, in, now)
		if !errors.Is(err, sql.ErrNoRows) {
			return p, err
		}
	}

	var row *sql.Row
	if in.ID == "" {
		row = tx.QueryRowContext(ctx,
			"INSERT INTO paste (id,title,body,lang,created,expires,burn,issuer,owner) VALUES(?,?,?,?,?,?,?,?,?) RETURNING "+fields,
			rand.Text(), in.Title, in.Body, in.Lang, now, expires, in.Burn, a.issuer, sub)
	} else {
		row = tx.QueryRowContext(ctx,
			"UPDATE paste SET title=?,body=?,lang=?,expires=CASE WHEN ?=-1 THEN expires ELSE ? END,burn=?,revision=revision+1 WHERE id=? AND "+versioned+" RETURNING "+fields,
			in.Title, in.Body, in.Lang, in.TTL, expires, in.Burn, in.ID, a.issuer, sub, now, in.Revision, in.Revision)
	}
	p, err := scan(row)
	if err != nil {
		return Paste{}, err
	}
	if in.RequestID != "" {
		_, err = tx.ExecContext(ctx, "INSERT INTO submission VALUES(?,?,?,?,?,?,?)",
			a.issuer, sub, in.RequestID, p.ID, p.Revision, in.TTL, now+3600)
		if err != nil {
			return Paste{}, err
		}
	}
	return p, tx.Commit()
}

// Only a missing receipt allows a new write. A retry cannot reset a timer,
// recreate a deleted one-time paste, or return another edit's content.
func (a *app) replay(ctx context.Context, tx *sql.Tx, sub string, in pasteRequest, now int64) (Paste, error) {
	var id string
	var revision, ttl int64
	err := tx.QueryRowContext(ctx, "SELECT paste_id,revision,ttl FROM submission WHERE issuer=? AND owner=? AND request_id=?",
		a.issuer, sub, in.RequestID).Scan(&id, &revision, &ttl)
	if err != nil {
		return Paste{}, err
	}
	// The first revision always belongs to a create with an empty input ID.
	originalID := id
	if revision == 1 {
		originalID = ""
	}
	if in.ID != originalID || ttl != in.TTL || (in.Revision != nil && *in.Revision != revision-1) {
		return Paste{}, errDuplicate
	}
	p, err := scan(tx.QueryRowContext(ctx, "SELECT "+fields+" FROM paste WHERE id=? AND "+owned, id, a.issuer, sub, now))
	if errors.Is(err, sql.ErrNoRows) {
		return Paste{}, errDuplicate
	}
	if err != nil {
		return Paste{}, err
	}
	if p.Revision != revision || p.Title != in.Title || p.Body != in.Body || p.Lang != in.Lang || p.Burn != in.Burn {
		return Paste{}, errDuplicate
	}
	return p, nil
}

func (a *app) writeError(w http.ResponseWriter, r *http.Request, sub string, in pasteRequest, err error) {
	if errors.Is(err, errDuplicate) {
		http.Error(w, "This submission has already been processed. Check your library.", 409)
		return
	}
	if errors.Is(err, sql.ErrNoRows) && in.Revision != nil {
		// A missing, expired or foreign paste must still look unavailable.
		var rev int64
		err = a.db.QueryRowContext(r.Context(), "SELECT revision FROM paste WHERE id=? AND "+owned, in.ID, a.issuer, sub, time.Now().Unix()).Scan(&rev)
		if err == nil {
			http.Error(w, "This paste has changed. Reopen it to see the latest version.", 409)
			return
		}
	}
	dbError(w, err)
}
