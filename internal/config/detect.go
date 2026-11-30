package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Detection is what Detect found in a repository.
type Detection struct {
	Config  Config
	Stack   string // "go", "pnpm", "npm", "rust", "python", or "" when nothing matched
	Warning string // set when nothing matched
}

// Detect picks check and install settings from the project files at the
// repository root, first match wins (SPEC §4.2). Base keeps its default; the
// caller detects it from git.
func Detect(root string) Detection {
	c := Default()
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(root, name))
		return err == nil || !errors.Is(err, fs.ErrNotExist)
	}
	typescript := exists("tsconfig.json")
	switch {
	case exists("go.mod"):
		c.Check = "go build ./... && go vet ./... && go test -short ./..."
		return Detection{Config: c, Stack: "go"}
	case exists("pnpm-lock.yaml"):
		c.Check = "pnpm -s test"
		if typescript {
			c.Check = "pnpm -s tsc --noEmit"
		}
		c.Install = "pnpm install --frozen-lockfile"
		c.Lockfiles = []string{"pnpm-lock.yaml"}
		c.Keep = []string{"node_modules"}
		return Detection{Config: c, Stack: "pnpm"}
	case exists("package-lock.json"):
		c.Check = "npm test --silent"
		if typescript {
			c.Check = "npx tsc --noEmit"
		}
		c.Install = "npm ci"
		c.Lockfiles = []string{"package-lock.json"}
		c.Keep = []string{"node_modules"}
		return Detection{Config: c, Stack: "npm"}
	case exists("Cargo.toml"):
		c.Check = "cargo check --all-targets"
		c.Keep = []string{"target"}
		return Detection{Config: c, Stack: "rust"}
	case exists("pyproject.toml"):
		c.Check = "python -m pytest -q -x"
		return Detection{Config: c, Stack: "python"}
	default:
		c.Check = "make test"
		return Detection{
			Config: c,
			Warning: "no go.mod, pnpm-lock.yaml, package-lock.json, Cargo.toml or pyproject.toml found, " +
				"so check is set to \"make test\"; edit " + FileName + " to change it",
		}
	}
}
