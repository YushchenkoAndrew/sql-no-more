package secret

import (
	"net/url"
	"strings"
	"testing"
)

func TestRedactURLMasksThePasswordOnly(t *testing.T) {
	cases := map[string]string{
		"postgres://app:s3cret@db.example.com:5432/focal?sslmode=require": "postgres://app:xxxxx@db.example.com:5432/focal?sslmode=require",
		"mysql://root:p%40ss@tcp(127.0.0.1:3306)/db":                      "mysql://root:xxxxx@tcp(127.0.0.1:3306)/db",
		"postgres://app@db/focal":                                         "postgres://app@db/focal",
		"postgres://db/focal":                                             "postgres://db/focal",
		"./database.db":                                                   "./database.db",
		"":                                                                "",
		"could not connect to postgres://u:pw@h/db: refused": "could not connect to postgres://u:xxxxx@h/db: refused",
		"sqlserver://sa:pw@host:1433?database=x":             "sqlserver://sa:xxxxx@host:1433?database=x",
	}

	for in, want := range cases {
		if got := RedactURL(in); got != want {
			t.Errorf("RedactURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRedactURLWithAnUnparsablePassword(t *testing.T) {
	// A password that has characters a URL parser refuses.
	got := RedactURL("postgres://app:pa ss^word@h/db")
	if strings.Contains(got, "word") && !strings.Contains(got, Mask) {
		t.Errorf("not masked: %q", got)
	}
}

func TestScrubMasksTheSecretWhereverItIs(t *testing.T) {
	const password = "p@ss/w:rd#1 é"

	escapedUserinfo := (&url.URL{User: url.UserPassword("u", password)}).String()
	texts := []string{
		"password is " + password,
		"dsn user=u password=" + password + " host=h",
		"postgres://u:" + url.QueryEscape(password) + "@h/db",
		"postgres:" + escapedUserinfo + "h/db",
		"path " + url.PathEscape(password),
	}

	for _, text := range texts {
		got := Scrub(text, password, "")
		if strings.Contains(got, password) || strings.Contains(got, url.QueryEscape(password)) || strings.Contains(got, url.PathEscape(password)) {
			t.Errorf("Scrub(%q) = %q", text, got)
		}
	}
}

func TestScrubDoesNotTouchTextWithoutSecrets(t *testing.T) {
	if got := Scrub("connection refused", "", ""); got != "connection refused" {
		t.Errorf("changed: %q", got)
	}
}
