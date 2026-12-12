package parser

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDecodeHeader(t *testing.T) {
	for in, want := range map[string]string{
		"=?UTF-8?B?67Cw66qF7IiZ?=":                   "배명숙",
		"=?UTF-8?B?67Cw66qF7IiZ?= <kim@example.org>": "배명숙 <kim@example.org>",
		"=?UTF-8?Q?Caf=C3=A9_menu?=":                 "Café menu",
		"=?UTF-8?B?7JWI?= =?UTF-8?B?64WV?=":          "안녕", // adjacent words join
		"=?ISO-8859-1?Q?Gr=FC=DFe?=":                 "Grüße",
		"Plain subject":                              "Plain subject",
		"=?EUC-KR?B?vsiz5w==?=":                      "=?EUC-KR?B?vsiz5w==?=", // unknown charset: unchanged
		"Price =? maybe":                             "Price =? maybe",
	} {
		if got := DecodeHeader(in); got != want {
			t.Errorf("DecodeHeader(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseHeadersDecodesNamesAndSubject(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.eml")
	raw := "From: =?UTF-8?B?67Cw66qF7IiZ?= <kim@example.org>\r\n" +
		"To: =?UTF-8?Q?Caf=C3=A9?= <cafe@example.org>, b@example.org\r\n" +
		"Subject: =?UTF-8?B?7JWI64WV?=\r\n\r\nbody\r\n"
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	h, err := ParseHeaders(path)
	if err != nil {
		t.Fatal(err)
	}
	if h.From != "배명숙 <kim@example.org>" || h.Subject != "안녕" {
		t.Errorf("From %q, Subject %q: want decoded text", h.From, h.Subject)
	}
	if len(h.To) != 2 || h.To[0] != "Café <cafe@example.org>" {
		t.Errorf("To = %q, want the first name decoded", h.To)
	}
}
