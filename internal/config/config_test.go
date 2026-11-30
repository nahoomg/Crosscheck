package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestLoadDefaultsAndValidation(t *testing.T) {
	tests := []struct {
		name    string
		toml    string
		want    func(*Config) // edits Default() into the expected config
		wantErr string        // substring; the error must also wrap ErrInvalid
	}{
		{
			name: "only check",
			toml: `check = "make test"`,
			want: func(c *Config) { c.Check = "make test" },
		},
		{
			name: "every field",
			toml: `base = "trunk"
check = "go build ./..."
install = "npm ci"
lockfiles = ["package-lock.json", "web/package-lock.json"]
keep = ["node_modules"]
lanes = 4
debounce = "500ms"
poll = "250ms"
check_timeout = "90s"
max_attribution_checks = 25
flaky_retry = false
`,
			want: func(c *Config) {
				c.Base, c.Check, c.Install = "trunk", "go build ./...", "npm ci"
				c.Lockfiles = []string{"package-lock.json", "web/package-lock.json"}
				c.Keep = []string{"node_modules"}
				c.Lanes, c.MaxAttributionChecks, c.FlakyRetry = 4, 25, false
				c.Debounce, c.Poll, c.CheckTimeout = 500*time.Millisecond, 250*time.Millisecond, 90*time.Second
			},
		},
		{name: "debounce zero is allowed", toml: "check = \"x\"\ndebounce = \"0s\"", want: func(c *Config) { c.Check, c.Debounce = "x", 0 }},
		{name: "invalid duration", toml: "check = \"x\"\ndebounce = \"fast\"", wantErr: `debounce: expected a duration such as "2s" or "5m", got "fast"`},
		{name: "invalid timeout", toml: "check = \"x\"\ncheck_timeout = \"5 minutes\"", wantErr: "check_timeout: expected a duration"},
		{name: "missing check", toml: `lanes = 2`, wantErr: "check: expected a command"},
		{name: "blank check", toml: `check = "   "`, wantErr: "check: expected a command"},
		{name: "too many lanes", toml: "check = \"x\"\nlanes = 9", wantErr: "lanes: expected a number from 1 to 8, got 9"},
		{name: "zero lanes", toml: "check = \"x\"\nlanes = 0", wantErr: "lanes: expected a number from 1 to 8, got 0"},
		{name: "attribution budget", toml: "check = \"x\"\nmax_attribution_checks = 101", wantErr: "max_attribution_checks: expected a number from 1 to 100, got 101"},
		{name: "zero poll", toml: "check = \"x\"\npoll = \"0s\"", wantErr: "poll: expected a duration greater than 0s"},
		{name: "negative debounce", toml: "check = \"x\"\ndebounce = \"-1s\"", wantErr: "debounce: expected a duration of 0s or more"},
		{name: "absolute lockfile", toml: "check = \"x\"\nlockfiles = [\"/etc/passwd\"]", wantErr: `lockfiles: expected paths relative to the repository root, got "/etc/passwd"`},
		{name: "escaping keep path", toml: "check = \"x\"\nkeep = [\"../outside\"]", wantErr: `keep: expected paths relative to the repository root, got "../outside"`},
		{name: "wrong type", toml: "check = \"x\"\nlanes = \"two\"", wantErr: "lanes"},
		{name: "unknown field", toml: "check = \"x\"\nlane = 2", wantErr: "unknown field lane"},
		{name: "syntax error", toml: `check = "unterminated`, wantErr: "line 1"},
		{name: "every problem at once", toml: "lanes = 0\npoll = \"0s\"", wantErr: "check: expected a command, got an empty string; lanes: expected"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse([]byte(tt.toml))
			if tt.wantErr != "" {
				if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want ErrInvalid containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := Default()
			tt.want(&want)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got  %+v\nwant %+v", got, want)
			}
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), FileName))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want ErrNotExist", err)
	}
}

func TestRenderRoundTrips(t *testing.T) {
	c := Default()
	c.Check = `go test ./... && echo "done \ ok"`
	c.Lockfiles = []string{"pnpm-lock.yaml"}
	c.Keep = []string{"node_modules", "dir with space"}
	c.CheckTimeout = 90 * time.Minute
	got, err := Parse(Render(c))
	if err != nil {
		t.Fatalf("rendered file doesn't parse: %v\n%s", err, Render(c))
	}
	if !reflect.DeepEqual(got, c) {
		t.Fatalf("round trip changed the config:\n got %+v\nwant %+v", got, c)
	}
}

func TestRenderMatchesSpecExample(t *testing.T) {
	c := Default()
	c.Check = "go build ./... && go vet ./... && go test -short ./..."
	want := `# Branch that agents' work lands on.
base = "main"
# Must pass on merged code. Runs as: sh -c "<check>" inside a lane.
check = "go build ./... && go vet ./... && go test -short ./..."
# Optional dependency install, run in a lane when a lockfile changes.
install = ""
# Paths, relative to the repo root, whose content triggers install.
lockfiles = []
# Ignored paths kept in lanes between checks, such as node_modules.
keep = []
lanes = 1
debounce = "2s"
poll = "1s"
check_timeout = "5m"
max_attribution_checks = 10
flaky_retry = true
`
	if got := string(Render(c)); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestFormatDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{
		2 * time.Second:         "2s",
		5 * time.Minute:         "5m",
		90 * time.Second:        "1m30s",
		time.Hour:               "1h",
		250 * time.Millisecond:  "250ms",
		time.Hour + time.Second: "1h0m1s",
	} {
		if got := FormatDuration(d); got != want {
			t.Errorf("FormatDuration(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestDetectStacks(t *testing.T) {
	tests := []struct {
		files                 []string
		stack, check, install string
		lockfiles, keep       []string
	}{
		{[]string{"go.mod", "package-lock.json"}, "go", "go build ./... && go vet ./... && go test -short ./...", "", []string{}, []string{}},
		{[]string{"pnpm-lock.yaml", "tsconfig.json"}, "pnpm", "pnpm -s tsc --noEmit", "pnpm install --frozen-lockfile", []string{"pnpm-lock.yaml"}, []string{"node_modules"}},
		{[]string{"pnpm-lock.yaml"}, "pnpm", "pnpm -s test", "pnpm install --frozen-lockfile", []string{"pnpm-lock.yaml"}, []string{"node_modules"}},
		{[]string{"package-lock.json", "tsconfig.json"}, "npm", "npx tsc --noEmit", "npm ci", []string{"package-lock.json"}, []string{"node_modules"}},
		{[]string{"package-lock.json"}, "npm", "npm test --silent", "npm ci", []string{"package-lock.json"}, []string{"node_modules"}},
		{[]string{"Cargo.toml"}, "rust", "cargo check --all-targets", "", []string{}, []string{"target"}},
		{[]string{"pyproject.toml"}, "python", "python -m pytest -q -x", "", []string{}, []string{}},
		{nil, "", "make test", "", []string{}, []string{}},
	}
	for _, tt := range tests {
		root := t.TempDir()
		for _, f := range tt.files {
			if err := os.WriteFile(filepath.Join(root, f), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		d := Detect(root)
		c := d.Config
		if d.Stack != tt.stack || c.Check != tt.check || c.Install != tt.install ||
			!reflect.DeepEqual(c.Lockfiles, tt.lockfiles) || !reflect.DeepEqual(c.Keep, tt.keep) {
			t.Errorf("files %v: got stack %q %+v", tt.files, d.Stack, c)
		}
		if (d.Warning != "") != (tt.stack == "") {
			t.Errorf("files %v: warning %q", tt.files, d.Warning)
		}
		if err := c.Validate(); err != nil {
			t.Errorf("files %v: detected config invalid: %v", tt.files, err)
		}
	}
}
