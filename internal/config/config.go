// Package config loads, validates, detects and writes .crosscheck.toml.
package config

import (
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// FileName is the configuration file at the repository root.
const FileName = ".crosscheck.toml"

// ErrInvalid wraps every error about the file's content.
var ErrInvalid = errors.New("invalid " + FileName)

// Config is the content of .crosscheck.toml (SPEC §4.2).
type Config struct {
	Base                 string        // branch that agents' work lands on
	Check                string        // run as sh -c "<check>" inside a lane
	Install              string        // optional dependency install
	Lockfiles            []string      // paths whose content triggers install
	Keep                 []string      // ignored paths kept in lanes between checks
	Lanes                int           // concurrent check lanes, 1 to 8
	Debounce             time.Duration // quiet time before a snapshot
	Poll                 time.Duration // how often worktrees are polled
	CheckTimeout         time.Duration // a check running longer is killed
	MaxAttributionChecks int           // check runs allowed after an all-in failure
	FlakyRetry           bool          // re-run a failing check once
}

// Default returns the defaults for every field except Check, which has none.
func Default() Config {
	return Config{
		Base:                 "main",
		Lockfiles:            []string{},
		Keep:                 []string{},
		Lanes:                1,
		Debounce:             2 * time.Second,
		Poll:                 time.Second,
		CheckTimeout:         5 * time.Minute,
		MaxAttributionChecks: 10,
		FlakyRetry:           true,
	}
}

// file mirrors the TOML keys. Pointers tell an absent key from a zero value.
type file struct {
	Base                 *string   `toml:"base"`
	Check                *string   `toml:"check"`
	Install              *string   `toml:"install"`
	Lockfiles            *[]string `toml:"lockfiles"`
	Keep                 *[]string `toml:"keep"`
	Lanes                *int      `toml:"lanes"`
	Debounce             *string   `toml:"debounce"`
	Poll                 *string   `toml:"poll"`
	CheckTimeout         *string   `toml:"check_timeout"`
	MaxAttributionChecks *int      `toml:"max_attribution_checks"`
	FlakyRetry           *bool     `toml:"flaky_retry"`
}

// Load reads and validates the file at path. A missing file returns an error
// that satisfies errors.Is(err, fs.ErrNotExist).
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("reading %s: %w", path, err)
	}
	return Parse(data)
}

// Parse decodes and validates the content of a .crosscheck.toml file.
func Parse(data []byte) (Config, error) {
	var f file
	md, err := toml.Decode(string(data), &f)
	if err != nil {
		return Config{}, fmt.Errorf("%w: %s", ErrInvalid, decodeMessage(err))
	}
	if keys := md.Undecoded(); len(keys) > 0 {
		names := make([]string, len(keys))
		for i, k := range keys {
			names[i] = k.String()
		}
		return Config{}, fmt.Errorf("%w: unknown field %s", ErrInvalid, strings.Join(names, ", "))
	}

	c := Default()
	setString(&c.Base, f.Base)
	setString(&c.Check, f.Check)
	setString(&c.Install, f.Install)
	if f.Lockfiles != nil {
		c.Lockfiles = *f.Lockfiles
	}
	if f.Keep != nil {
		c.Keep = *f.Keep
	}
	if f.Lanes != nil {
		c.Lanes = *f.Lanes
	}
	if f.MaxAttributionChecks != nil {
		c.MaxAttributionChecks = *f.MaxAttributionChecks
	}
	if f.FlakyRetry != nil {
		c.FlakyRetry = *f.FlakyRetry
	}
	for _, d := range []struct {
		name string
		src  *string
		dst  *time.Duration
	}{
		{"debounce", f.Debounce, &c.Debounce},
		{"poll", f.Poll, &c.Poll},
		{"check_timeout", f.CheckTimeout, &c.CheckTimeout},
	} {
		if d.src == nil {
			continue
		}
		v, err := time.ParseDuration(*d.src)
		if err != nil {
			return Config{}, fmt.Errorf("%w: %s: expected a duration such as \"2s\" or \"5m\", got %q", ErrInvalid, d.name, *d.src)
		}
		*d.dst = v
	}
	return c, c.Validate()
}

func setString(dst, src *string) {
	if src != nil {
		*dst = *src
	}
}

// decodeMessage turns a TOML error into one line that names the key.
func decodeMessage(err error) string {
	var pe toml.ParseError
	if errors.As(err, &pe) {
		msg := fmt.Sprintf("line %d: %s", pe.Position.Line, pe.Message)
		if pe.LastKey != "" {
			msg = pe.LastKey + ": " + msg
		}
		return msg
	}
	return strings.TrimPrefix(err.Error(), "toml: ")
}

// Validate checks every field and reports all problems at once.
func (c Config) Validate() error {
	var problems []string
	add := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }
	if strings.TrimSpace(c.Base) == "" {
		add("base: expected a branch name, got an empty string")
	}
	if strings.TrimSpace(c.Check) == "" {
		add("check: expected a command, got an empty string")
	}
	if c.Lanes < 1 || c.Lanes > 8 {
		add("lanes: expected a number from 1 to 8, got %d", c.Lanes)
	}
	if c.MaxAttributionChecks < 1 || c.MaxAttributionChecks > 100 {
		add("max_attribution_checks: expected a number from 1 to 100, got %d", c.MaxAttributionChecks)
	}
	if c.Debounce < 0 {
		add("debounce: expected a duration of 0s or more, got %s", c.Debounce)
	}
	if c.Poll <= 0 {
		add("poll: expected a duration greater than 0s, got %s", c.Poll)
	}
	if c.CheckTimeout <= 0 {
		add("check_timeout: expected a duration greater than 0s, got %s", c.CheckTimeout)
	}
	for _, list := range []struct {
		name  string
		paths []string
	}{{"lockfiles", c.Lockfiles}, {"keep", c.Keep}} {
		for _, p := range list.paths {
			if !isRepoPath(p) {
				add("%s: expected paths relative to the repository root, got %q", list.name, p)
			}
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%w: %s", ErrInvalid, strings.Join(problems, "; "))
	}
	return nil
}

// isRepoPath reports whether p is a non-empty relative path that stays inside
// the repository.
func isRepoPath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.ContainsRune(p, 0) {
		return false
	}
	clean := path.Clean(p)
	return clean != "." && clean != ".." && !strings.HasPrefix(clean, "../")
}

// Render returns the file content for c, with a comment above each key that
// needs one, in the order SPEC §4.2 shows.
func Render(c Config) []byte {
	var b strings.Builder
	line := func(comment, key, value string) {
		if comment != "" {
			b.WriteString("# " + comment + "\n")
		}
		b.WriteString(key + " = " + value + "\n")
	}
	line("Branch that agents' work lands on.", "base", quote(c.Base))
	line(`Must pass on merged code. Runs as: sh -c "<check>" inside a lane.`, "check", quote(c.Check))
	line("Optional dependency install, run in a lane when a lockfile changes.", "install", quote(c.Install))
	line("Paths, relative to the repo root, whose content triggers install.", "lockfiles", quoteList(c.Lockfiles))
	line("Ignored paths kept in lanes between checks, such as node_modules.", "keep", quoteList(c.Keep))
	line("", "lanes", strconv.Itoa(c.Lanes))
	line("", "debounce", quote(FormatDuration(c.Debounce)))
	line("", "poll", quote(FormatDuration(c.Poll)))
	line("", "check_timeout", quote(FormatDuration(c.CheckTimeout)))
	line("", "max_attribution_checks", strconv.Itoa(c.MaxAttributionChecks))
	line("", "flaky_retry", strconv.FormatBool(c.FlakyRetry))
	return []byte(b.String())
}

// FormatDuration writes d the way people do, dropping zero units:
// 5m rather than 5m0s, 1h rather than 1h0m0s.
func FormatDuration(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// quote writes s as a TOML basic string.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func quoteList(items []string) string {
	q := make([]string, len(items))
	for i, s := range items {
		q[i] = quote(s)
	}
	return "[" + strings.Join(q, ", ") + "]"
}
