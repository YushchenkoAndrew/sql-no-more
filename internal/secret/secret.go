// Package secret keeps passwords out of what is shown or logged: the text of an
// error, a message on the screen, a line of a log.
package secret

import (
	"net/url"
	"regexp"
	"strings"
)

// Mask is what stands in the place of a password.
const Mask = "xxxxx"

// urlWithPassword finds the user:password@ of a URL, also when the URL is part
// of a longer text (an error message) or cannot be parsed.
var urlWithPassword = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.\-]*://[^\s:/@?#]*):([^@/?#\n]*)@`)

// RedactURL gives the URL with the password of its user information masked. A
// text that is not a URL is returned as it is. It works on a text with a URL in
// it too, which is what the error of a driver is.
func RedactURL(text string) string {
	return urlWithPassword.ReplaceAllString(text, "${1}:"+Mask+"@")
}

// Scrub masks every one of the secrets where it is in the text, and the
// password of every URL in it. A secret that is empty is ignored. The secret is
// looked for as it is and as a URL writes it (escaped), because that is how it
// reaches an error message.
func Scrub(text string, secrets ...string) string {
	text = RedactURL(text)

	for _, secret := range secrets {
		if secret == "" {
			continue
		}

		text = strings.ReplaceAll(text, secret, Mask)

		if escaped := url.QueryEscape(secret); escaped != secret {
			text = strings.ReplaceAll(text, escaped, Mask)
		}

		if escaped := url.PathEscape(secret); escaped != secret {
			text = strings.ReplaceAll(text, escaped, Mask)
		}

		if escaped := (&url.URL{User: url.UserPassword("u", secret)}).String(); escaped != "" {
			// u:<escaped>@
			if inner, ok := strings.CutPrefix(escaped, "//u:"); ok {
				text = strings.ReplaceAll(text, strings.TrimSuffix(inner, "@"), Mask)
			}
		}
	}

	return text
}
