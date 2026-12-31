package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExitCodes(t *testing.T) {
	for reply, want := range map[string]int{
		`{"action":1,"status":"done"}`:                   0,
		`{"action":1,"status":"waiting"}`:                3,
		`{"action":1,"status":"rejected","reason":"ne"}`: 4,
		`{"action":1,"status":"cancelled"}`:              4,
		`{"action":1,"status":"failed"}`:                 1,
		`{"action":1,"status":"unknown"}`:                5,
		`{"action":1,"status":"running"}`:                5,
		`nonsense`:                                       5,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			if r.URL.Path != "/sasek/v1/tools/ifttt.fire" || r.Header.Get("X-Sasek-Token") != "t" ||
				string(body) != `{"args":{"event":"sasek_test","value1":"ahoj světe"}}` {
				t.Errorf("%s %s", r.URL.Path, body)
			}
			io.WriteString(w, reply)
		}))
		var out bytes.Buffer
		if got := run([]string{"ifttt", "fire", "sasek_test", "ahoj světe"}, srv.URL, "t", &out); got != want {
			t.Errorf("%s: exit %d, want %d (%s)", reply, got, want, out.String())
		}
		srv.Close()
	}
	var out bytes.Buffer
	if got := run([]string{"mail", "send"}, "http://unused.test", "t", &out); got != 1 || !strings.Contains(out.String(), "usage") {
		t.Errorf("unknown command: %d %s", got, out.String())
	}
}
