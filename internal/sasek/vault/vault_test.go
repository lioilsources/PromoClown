package vault

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lioilsources/promoclown/internal/sasek/policy"
)

func TestKeygenKeepsTheKey(t *testing.T) {
	v := &Vault{KeyFile: filepath.Join(t.TempDir(), "age.key")}
	a, err := v.Keygen()
	if err != nil {
		t.Fatal(err)
	}
	b, err := v.Keygen()
	if err != nil || a != b || !strings.HasPrefix(a, "age1") {
		t.Fatalf("%q, %q, %v", a, b, err)
	}
	if st, _ := os.Stat(v.KeyFile); st.Mode().Perm() != 0o600 {
		t.Fatalf("key mode %v", st.Mode())
	}
}

func TestSetAndRead(t *testing.T) {
	bin, err := exec.LookPath("sops")
	if p := os.Getenv("SOPS"); p != "" {
		bin, err = p, nil
	}
	if err != nil {
		t.Skip("sops is not installed; set SOPS=<binary>")
	}
	ctx := context.Background()
	dir := t.TempDir()
	v := &Vault{Dir: dir, KeyFile: filepath.Join(dir, "age.key"), Sops: bin}
	canary := "canary-" + strings.Repeat("x", 9)
	if err := v.Set(ctx, "ifttt_key", canary); err != nil {
		t.Fatal(err)
	}
	if err := v.Set(ctx, "second", "2"); err != nil {
		t.Fatal(err)
	}
	all, err := v.All(ctx)
	if err != nil || all["ifttt_key"] != canary || all["second"] != "2" {
		t.Fatalf("%d secrets, %v", len(all), err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, policy.SecretsFile))
	if strings.Contains(string(raw), canary) {
		t.Fatal("the value is in plain text")
	}
	names, err := policy.SecretNames(dir)
	if err != nil || strings.Join(names, ",") != "ifttt_key,second" {
		t.Fatalf("%v, %v", names, err)
	}
	if err := v.Set(ctx, "Bad Name", "x"); err == nil {
		t.Fatal("bad name accepted")
	}
}
