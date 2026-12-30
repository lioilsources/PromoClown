package main

import (
	"strings"
	"testing"
)

func TestBrainTokenIsItsOwn(t *testing.T) {
	agent, admin := strings.Repeat("a", 32), strings.Repeat("b", 32)
	for name, c := range map[string]struct {
		brain, want string
	}{
		"off":         {"", ""},
		"own":         {strings.Repeat("c", 32), ""},
		"short":       {"c", "at least 32"},
		"agent token": {agent, "must differ"},
		"admin token": {admin, "must differ"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("PROMO_AGENT_TOKEN", agent)
			t.Setenv("PROMO_ADMIN_TOKEN", admin)
			t.Setenv("TELEGRAM_APPROVAL_BOT_TOKEN", "t")
			t.Setenv("TELEGRAM_ALLOWED_USER_IDS", "1")
			t.Setenv("SASEK_BROKER_URL", "http://spark.test")
			t.Setenv("SASEK_BRAIN_TOKEN", c.brain)
			_, err := loadConfig()
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
				t.Errorf("err = %v, want %q", err, c.want)
			}
		})
	}
}
