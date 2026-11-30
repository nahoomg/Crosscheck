package lane

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

var _ Runner = (*Manager)(nil)

// Run checks commit in lane name: it takes the lane's lock, creates the lane
// if needed, prepares it (SPEC §6.5) and runs the check. When an install
// runs and fails, its result is returned in place of the check's.
func (m *Manager) Run(ctx context.Context, name, commit string) (Result, error) {
	release, err := m.Acquire(ctx, name)
	if err != nil {
		return Result{}, err
	}
	defer release()
	if err := m.ensureLane(ctx, name); err != nil {
		return Result{}, err
	}
	install, err := m.prepare(ctx, name, commit)
	if install != nil && (err != nil || !install.Passed) {
		res := *install
		res.Output = "install failed: " + m.opts.Install + "\n" + res.Output
		return res, err
	}
	if err != nil {
		return Result{}, err
	}
	return shell(ctx, m.Path(name), name, "check", m.opts.Check, m.opts.Timeout)
}

// prepare checks out commit in lane name, removes everything untracked
// except the keep paths, and runs install when the lockfiles at commit differ
// from the lane's last successful install. It returns the install's result,
// or nil when no install ran. The caller holds the lane's lock.
func (m *Manager) prepare(ctx context.Context, name, commit string) (*Result, error) {
	dir := m.Path(name)
	if err := m.repo.CheckoutDetached(ctx, dir, commit); err != nil {
		return nil, err
	}
	if err := m.repo.Clean(ctx, dir, m.opts.Keep); err != nil {
		return nil, err
	}
	if m.opts.Install == "" {
		return nil, nil
	}
	hash, err := m.lockfileHash(ctx, commit)
	if err != nil {
		return nil, err
	}
	stamp := filepath.Join(m.dir, name+".install")
	prev, err := os.ReadFile(stamp)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("reading %s: %w", stamp, err)
	}
	if strings.TrimSpace(string(prev)) == hash {
		return nil, nil
	}
	res, err := shell(ctx, dir, name, "install", m.opts.Install, m.opts.Timeout)
	if err == nil && res.Passed {
		if werr := os.WriteFile(stamp, []byte(hash+"\n"), 0o600); werr != nil {
			return &res, fmt.Errorf("recording the install of lane %s: %w", name, werr)
		}
	}
	return &res, err
}

// lockfileHash summarises the content of every lockfile at commit. A
// missing lockfile counts as empty content.
func (m *Manager) lockfileHash(ctx context.Context, commit string) (string, error) {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "install %s\n", m.opts.Install)
	for _, p := range m.opts.Lockfiles {
		blob, err := m.repo.BlobID(ctx, commit, p)
		if err != nil {
			return "", err
		}
		_, _ = fmt.Fprintf(h, "%s\x00%s\n", p, blob)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
