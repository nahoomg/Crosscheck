package config

import (
	"testing"

	"github.com/nahoomg/crosscheck/internal/testutil"
)

// TestMain links testutil, which defines the -update flag that
// go test ./... -update passes to every package.
func TestMain(m *testing.M) { testutil.Main(m) }
