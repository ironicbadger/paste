package main

import (
	"database/sql"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestConcurrentEdits(t *testing.T) {
	a := editorFixture(t)
	p := decodePaste(t, a.call("POST", "/save", `{"Body":"original"}`, "alex"))
	if p.Revision != 1 {
		t.Fatal("initial revision", p.Revision)
	}
	edit := fmt.Sprintf(`{"ID":%q,"Body":"update","Revision":1}`, p.ID)
	for _, path := range []string{"/save", "/delete"} {
		requireStatus(t, a.call("POST", path, edit, "bob"), 404)
	}
	changes := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { changes <- a.call("POST", "/save", edit, "alex") }()
	}
	first, second := <-changes, <-changes
	if first.Code == 409 {
		first, second = second, first
	}
	if updated := decodePaste(t, first); updated.Revision != 2 || updated.Body != "update" {
		t.Fatal(updated)
	}
	requireStatus(t, second, 409)
	requireStatus(t, a.call("POST", "/delete", edit, "alex"), 409)
	requireStatus(t, a.call("POST", "/delete", fmt.Sprintf(`{"ID":%q,"Revision":2}`, p.ID), "alex"), 204)
	requireStatus(t, a.call("POST", "/save", edit, "alex"), 404)
}

func TestCreateRetry(t *testing.T) {
	a := editorFixture(t)
	const data = `{"Body":"one copy","RequestID":"unique","TTL":3600,"Burn":true}`
	replies := make(chan *httptest.ResponseRecorder, 5)
	for range cap(replies) {
		go func() { replies <- a.call("POST", "/save", data, "alex") }()
	}
	p := decodePaste(t, <-replies)
	for i := 1; i < cap(replies); i++ {
		if retry := decodePaste(t, <-replies); retry != p {
			t.Fatalf("different response on retry: %+v", retry)
		}
	}
	if other := decodePaste(t, a.call("POST", "/save", data, "bob")); other.ID == p.ID {
		t.Fatal("shared receipt")
	}
	for _, change := range []string{strings.Replace(data, "one", "two", 1), strings.Replace(data, "3600", "0", 1)} {
		requireStatus(t, a.call("POST", "/save", change, "alex"), 409)
	}
	requireStatus(t, a.call("POST", "/p/"+p.ID, "reveal=yes", ""), 200)
	requireStatus(t, a.call("POST", "/save", data, "alex"), 409)
	if w := a.call("GET", "/library", "", "alex"); strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatal("retry recreated a consumed paste")
	}
	if _, err := a.db.Exec("UPDATE submission SET expires=1"); err != nil {
		t.Fatal(err)
	}
	a.clean()
	var n int
	if err := a.db.QueryRow("SELECT count(*) FROM submission").Scan(&n); err != nil || n != 0 {
		t.Fatal("receipt cleanup", err, n)
	}
}

func TestRevisionMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE paste(id TEXT PRIMARY KEY,title TEXT,body TEXT,lang TEXT,created INTEGER,expires INTEGER,burn INTEGER,issuer TEXT,owner TEXT);
		INSERT INTO paste VALUES('legacy','title','preserved','go',1,0,0,'tailscale','alex')`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		db, err = openDB(path)
		if err != nil {
			t.Fatal(err)
		}
		p, err := scan(db.QueryRow("SELECT " + fields + " FROM paste WHERE id='legacy'"))
		if err != nil || p.Body != "preserved" || p.Revision != 1 {
			t.Fatal("migration", err, p)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEditRetry(t *testing.T) {
	a := editorFixture(t)
	p := decodePaste(t, a.call("POST", "/save", `{"Body":"first","RequestID":"a","TTL":3600}`, "alex"))
	edit := fmt.Sprintf(`{"ID":%q,"Body":"second","RequestID":"b","Revision":1,"TTL":-1}`, p.ID)
	updated := decodePaste(t, a.call("POST", "/save", edit, "alex"))
	if updated.Expires != p.Expires || updated.Revision != 2 {
		t.Fatal("changed expiry or unexpected revision", updated)
	}
	if retry := decodePaste(t, a.call("POST", "/save", edit, "alex")); retry != updated {
		t.Fatal("edit applied twice")
	}
	requireStatus(t, a.call("POST", "/save", strings.Replace(edit, "second", "different", 1), "alex"), 409)
	requireStatus(t, a.call("POST", "/save", strings.Replace(edit, "-1", "0", 1), "alex"), 409)
	latest := fmt.Sprintf(`{"ID":%q,"Body":"third","RequestID":"c","Revision":2,"TTL":86400}`, p.ID)
	last := decodePaste(t, a.call("POST", "/save", latest, "alex"))
	if retry := decodePaste(t, a.call("POST", "/save", latest, "alex")); retry != last {
		t.Fatal("expiry changed on retry")
	}
	requireStatus(t, a.call("POST", "/save", edit, "alex"), 409)
}

func TestSubmissionRollback(t *testing.T) {
	a := editorFixture(t)
	const data = `{"Body":"retry","RequestID":"lost"}`
	if _, err := a.db.Exec("CREATE TEMP TRIGGER reject BEFORE INSERT ON submission BEGIN SELECT RAISE(ABORT, 'write failed'); END"); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, a.call("POST", "/save", data, "alex"), 500)
	if w := a.call("GET", "/library", "", "alex"); strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatal("partial write after failed receipt")
	}
	if _, err := a.db.Exec("DROP TRIGGER reject"); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, a.call("POST", "/save", data, "alex"), 200)
}

func TestPragmasAfterReconnect(t *testing.T) {
	a := fixture(t)
	a.db.SetMaxIdleConns(0)
	for name, want := range map[string]int{"secure_delete": 1, "busy_timeout": 5000} {
		var got int
		if err := a.db.QueryRow("PRAGMA " + name).Scan(&got); err != nil || got != want {
			t.Fatalf("%s after reconnect: got %d, want %d (%v)", name, got, want, err)
		}
	}
}
