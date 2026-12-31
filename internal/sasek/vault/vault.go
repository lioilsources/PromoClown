// Package vault opens the encrypted secrets. Only sasek-exec uses it: the age
// key is mounted into that container and nowhere else.
package vault

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"filippo.io/age"
	"github.com/lioilsources/promoclown/internal/sasek/policy"
)

type Vault struct {
	Dir     string // working copy of the vault
	KeyFile string // age identity
	Sops    string // sops binary
	mu      sync.Mutex
}

var secretName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,59}$`)

// Keygen creates the identity if there is none and returns its public half.
func (v *Vault) Keygen() (string, error) {
	if raw, err := os.ReadFile(v.KeyFile); err == nil {
		ids, err := age.ParseIdentities(bytes.NewReader(raw))
		if err != nil {
			return "", errors.New("the key file exists but holds no age identity")
		}
		id, ok := ids[0].(*age.X25519Identity)
		if !ok {
			return "", errors.New("the key file holds another kind of identity")
		}
		return id.Recipient().String(), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	id, err := age.GenerateX25519Identity()
	if err != nil {
		return "", err
	}
	f, err := os.OpenFile(v.KeyFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := fmt.Fprintf(f, "# public key: %s\n%s\n", id.Recipient(), id); err != nil {
		return "", err
	}
	return id.Recipient().String(), f.Close()
}

func (v *Vault) path() string { return filepath.Join(v.Dir, policy.SecretsFile) }

func (v *Vault) sops(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, v.Sops, args...)
	cmd.Env = []string{"SOPS_AGE_KEY_FILE=" + v.KeyFile, "HOME=/nonexistent", "PATH="}
	cmd.Stdin = bytes.NewReader(stdin)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		// sops reports files and keys, never decrypted values.
		return nil, fmt.Errorf("sops %s: %w: %s", args[0], err, strings.TrimSpace(errOut.String()))
	}
	return out.Bytes(), nil
}

// All decrypts every secret. The result must not outlive the action.
func (v *Vault) All(ctx context.Context) (map[string]string, error) {
	if _, err := os.Stat(v.path()); errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	raw, err := v.sops(ctx, nil, "decrypt", "--output-type", "json", v.path())
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if err := json.Unmarshal(raw, &out); err != nil {
		// The error of a type mismatch could quote a value.
		return nil, errors.New("secrets must be a flat map of strings")
	}
	return out, nil
}

// Set stores one secret. The value travels through stdin only, never argv.
func (v *Vault) Set(ctx context.Context, name, value string) error {
	if !secretName.MatchString(name) {
		return errors.New("secret name: only a-z, 0-9 and _")
	}
	if value == "" {
		return errors.New("the value is empty")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	recipient, err := v.Keygen()
	if err != nil {
		return err
	}
	all, err := v.All(ctx)
	if err != nil {
		return err
	}
	all[name] = value
	plain, err := json.Marshal(all)
	if err != nil {
		return err
	}
	sealed, err := v.sops(ctx, plain, "encrypt", "--age", recipient, "--input-type", "json", "--output-type", "yaml",
		"--filename-override", policy.SecretsFile, "/dev/stdin")
	if err != nil {
		return err
	}
	tmp := v.path() + ".tmp"
	if err := os.WriteFile(tmp, sealed, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, v.path())
}
