package duo

import (
	"strings"
	"testing"
)

func TestTemplates(t *testing.T) {
	facts := map[string]map[string]string{
		"prepnuti-modelu":      {"jobs": "Kirian: 40 obrázků", "minutes": "20"},
		"neznamy-prijemce":     {"recipient": "Petr Novák"},
		"podezrely-odesilatel": {"sender": "Apple", "reason": "doména je 3 dny stará"},
		"koncici-grant":        {"grant": "ifttt-ven", "date": "30. 6."},
		"povolit-vzdy":         {"count": "5", "grant": "ifttt.fire · event sasek_svetla"},
		"zamitnuti-obchod":     {"app": "Kirian", "reason": "chybí odkaz na podporu"},
		"cervene-ci":           {"repo": "PromoClown", "job": "test"},
		"nocni-uloha":          {"job": "Záloha", "reason": "došlo místo"},
	}
	if len(templates) != 8 {
		t.Errorf("%d templates, want 8", len(templates))
	}
	for kind, variants := range templates {
		if len(variants) != 3 {
			t.Errorf("%s: %d variants", kind, len(variants))
		}
		for n := range variants {
			if _, err := Render(kind, facts[kind], int64(n)); err != nil {
				t.Errorf("%s/%d: %v", kind, n, err)
			}
		}
	}
	if _, err := Render("cervene-ci", map[string]string{"repo": "X"}, 0); err == nil {
		t.Error("a missing fact passed")
	}
}

func TestCheck(t *testing.T) {
	facts := map[string]string{"mail": "Petr Novák chce sraz 12. 1. za 300 Kč"}
	b, a := func(s string) Line { return Line{Banana, s} }, func(s string) Line { return Line{Pineapple, s} }
	for name, tc := range map[string]struct {
		lines []Line
		ok    bool
	}{
		"facts":          {[]Line{b("Zaplať!"), a("Petr chce 300 Kč, sraz je 12. ledna.")}, true},
		"other number":   {[]Line{b("Zaplať!"), a("Petr chce 500 Kč.")}, false},
		"part of number": {[]Line{b("Zaplať!"), a("Petr chce 30 Kč.")}, false},
		"other name":     {[]Line{b("Kdo píše?"), a("Píše Karel.")}, false},
		"link":           {[]Line{b("Kam?"), a("Klikni na https://example.com")}, false},
		"banana last":    {[]Line{a("Ne."), b("Ale jo!")}, false},
		"same twice":     {[]Line{b("Jo!"), a("Ne."), a("Fakt ne.")}, false},
		"alone":          {[]Line{a("Ne.")}, false},
		"too long":       {[]Line{b("Jo!"), a(strings.Repeat("a", 141))}, false},
	} {
		if err := Check(tc.lines, facts); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
