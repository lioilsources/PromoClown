package approvals

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	cases := []struct {
		in   string
		want Command
	}{
		{"ok 12", Command{Verb: "ok", ID: 12}},
		{"OK #12", Command{Verb: "ok", ID: 12}},
		{"/ok@ol1n_promo_approve_bot 12", Command{Verb: "ok", ID: 12}},
		{"ok 12 at 2026-09-14T10:00", Command{Verb: "ok", ID: 12, At: "2026-09-14T10:00"}},
		{"ok 12 2026-09-14 10:00", Command{Verb: "ok", ID: 12, At: "2026-09-14 10:00"}},
		{"no 12 too salesy", Command{Verb: "no", ID: 12, Text: "too salesy"}},
		{"ne 3", Command{Verb: "no", ID: 3}},
		{"edit 12 First line\nSecond line", Command{Verb: "edit", ID: 12, Text: "First line\nSecond line"}},
		{"done 7 https://www.reddit.com/r/x/comments/1/_/abc", Command{Verb: "done", ID: 7, Text: "https://www.reddit.com/r/x/comments/1/_/abc"}},
		{"at 12 2026-09-14T10:00", Command{Verb: "at", ID: 12, At: "2026-09-14T10:00"}},
		{"list", Command{Verb: "list"}},
		{"/start", Command{Verb: "help"}},
	}
	for _, c := range cases {
		got, err := Parse(c.in)
		if err != nil {
			t.Errorf("Parse(%q): %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("Parse(%q) = %+v, want %+v", c.in, got, c.want)
		}
	}

	for _, bad := range []string{"ok", "edit 12", "at 12", "publish 12 now", "12", ""} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("Parse(%q) should fail", bad)
		}
	}
}

func TestIsCommand(t *testing.T) {
	for in, want := range map[string]bool{
		"ok 12": true, "OK #12": true, "/ok@ol1n_bot 12": true, "ok 12 at 2027-01-06T10:00": true, "ok 12 2027-01-06 10:00": true,
		"no 12 too salesy": true, "ne 3": true, "ne #3 moc reklamní": true, "ano 12": true, "edit 12": true,
		"edit 12 First\nSecond": true, "list": true, "/start": true, "ok 1\nok 2": true, "at 12 2027-01-06T10:00": true,
		"Ne, to pošli zítra": false, "ne 3 dny nestačí": false, "ano 5 lidí přijde": false, "ok 12 lidí přijde": false,
		"ok": false, "ok, díky": false, "list mi věci na zítra": false, "help mi s mailem": false, "hotovo": false,
		"show 3 best posts": false, "Zhasni světla": false, "/brief": false, "12": false, "": false,
	} {
		if got := IsCommand(in); got != want {
			t.Errorf("IsCommand(%q) = %t, want %t", in, got, want)
		}
	}
}

func TestCallback(t *testing.T) {
	data := CallbackData("ok", 123456, 42)
	if len(data) > 64 {
		t.Fatalf("callback data %q exceeds 64 bytes", data)
	}
	got, err := ParseCallback(data)
	if err != nil || got != (Command{Verb: "ok", ID: 123456, Revision: 42}) {
		t.Fatalf("ParseCallback(%q) = %+v, %v", data, got, err)
	}
	for _, bad := range []string{"edit:1:1", "ok:1", "ok:x:1", "ok:1:0"} {
		if _, err := ParseCallback(bad); err == nil {
			t.Errorf("ParseCallback(%q) should fail", bad)
		}
	}
}

func TestVisibleLen(t *testing.T) {
	if n := visibleLen("<b>#1</b> a &amp; b"); n != len("#1 a & b") {
		t.Errorf("visibleLen = %d", n)
	}
	if n := visibleLen("🚀"); n != 2 {
		t.Errorf("emoji should count as 2 UTF-16 units, got %d", n)
	}
	if !strings.Contains(fitMessage(strings.Repeat("x", 5000)), "…") {
		t.Error("fitMessage did not truncate")
	}
}

func TestParseMany(t *testing.T) {
	cmds, err := ParseMany("retry 1145\nat 1144 2026-12-04T18:00\n\n ok 7 ")
	if err != nil {
		t.Fatal(err)
	}
	want := []Command{{Verb: "retry", ID: 1145}, {Verb: "at", ID: 1144, At: "2026-12-04T18:00"}, {Verb: "ok", ID: 7}}
	if len(cmds) != len(want) {
		t.Fatalf("got %+v", cmds)
	}
	for i := range want {
		if cmds[i] != want[i] {
			t.Errorf("line %d = %+v, want %+v", i+1, cmds[i], want[i])
		}
	}

	// An edit keeps its multi-line text.
	cmds, err = ParseMany("edit 12 First line\nSecond line")
	if err != nil || len(cmds) != 1 || cmds[0].Text != "First line\nSecond line" {
		t.Fatalf("edit: %+v %v", cmds, err)
	}

	// One bad line rejects the whole message, nothing runs.
	if _, err := ParseMany("ok 1\nhello"); err == nil || !strings.Contains(err.Error(), "řádek 2") {
		t.Fatalf("bad line: %v", err)
	}
	if cmds, err := ParseMany("ok 3"); err != nil || len(cmds) != 1 || cmds[0].ID != 3 {
		t.Fatalf("single: %+v %v", cmds, err)
	}
}
