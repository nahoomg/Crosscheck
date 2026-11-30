package lane

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestShellReportsExitCodeAndEnvironment(t *testing.T) {
	t.Setenv("GIT_DIR", "/somewhere/else")
	res, err := shell(context.Background(), t.TempDir(), "3", "check",
		`echo "$CROSSCHECK $CROSSCHECK_LANE $CI ${GIT_DIR:-unset}"; echo oops >&2; exit 7`, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed || res.ExitCode != 7 || res.TimedOut {
		t.Fatalf("result %+v, want a failure with exit 7", res)
	}
	if res.Output != "1 3 1 unset\noops\n" {
		t.Fatalf("output = %q", res.Output)
	}
	if res, err := shell(context.Background(), t.TempDir(), "1", "check", "true", 0); err != nil || !res.Passed || res.ExitCode != 0 {
		t.Fatalf("true with no timeout: %+v, %v", res, err)
	}
}

func TestShellReportsSignalExit(t *testing.T) {
	res, err := shell(context.Background(), t.TempDir(), "1", "check", "kill -9 $$", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed || res.ExitCode != 137 {
		t.Fatalf("result %+v, want exit 137", res)
	}
}

func TestAC3_3_TimeoutReported(t *testing.T) {
	start := time.Now()
	res, err := shell(context.Background(), t.TempDir(), "1", "check", "echo started; sleep 30", 300*time.Millisecond)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
	if err.Error() != "check timed out after 300ms" {
		t.Fatalf("message = %q, want it to name the configured duration", err)
	}
	if !res.TimedOut || res.Passed || res.Output != "started\n" {
		t.Fatalf("result %+v", res)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("timeout took %v", elapsed)
	}
	if _, err := shell(context.Background(), t.TempDir(), "1", "install", "sleep 30", 200*time.Millisecond); err == nil || err.Error() != "install timed out after 200ms" {
		t.Fatalf("install timeout message = %v", err)
	}
}

func TestShellChildHoldingOutputDoesNotHang(t *testing.T) {
	start := time.Now()
	res, err := shell(context.Background(), t.TempDir(), "1", "check", "sleep 30 & echo done", time.Minute)
	if err != nil || !res.Passed || res.Output != "done\n" {
		t.Fatalf("result %+v, %v", res, err)
	}
	if elapsed := time.Since(start); elapsed > killGrace+2*time.Second {
		t.Fatalf("Wait hung for %v", elapsed)
	}
}

func TestOutputRingBufferStripsANSI(t *testing.T) {
	tl := newTail(10)
	for _, s := range []string{"0123456789", "abcdef", "ghij"} {
		if _, err := tl.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	if got := tl.String(); got != "abcdefghij" {
		t.Fatalf("tail = %q, want the last 10 bytes", got)
	}
	big := newTail(maxOutput)
	for range 300 {
		_, _ = big.Write([]byte(strings.Repeat("x", 1000)))
	}
	if n := len(big.String()); n != maxOutput {
		t.Fatalf("kept %d bytes, want %d", n, maxOutput)
	}
	utf := newTail(3)
	_, _ = utf.Write([]byte("ab€c")) // € is 3 bytes; the last 3 bytes start inside it
	if got := utf.String(); got != "c" {
		t.Fatalf("tail started inside a character: %q", got)
	}

	res, err := shell(context.Background(), t.TempDir(), "1", "check",
		`printf '\033[31mred\033[0m \033]0;title\007plain\n'; printf '%070000d' 0 | tr 0 y; echo; echo last`, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Output) > maxOutput || !strings.HasSuffix(res.Output, "y\nlast\n") {
		t.Fatalf("output is %d bytes ending %q", len(res.Output), res.Output[max(0, len(res.Output)-12):])
	}
	short, err := shell(context.Background(), t.TempDir(), "1", "check", `printf '\033[31mred\033[0m \033]0;title\007plain\n'`, time.Minute)
	if err != nil || short.Output != "red plain\n" {
		t.Fatalf("ANSI not stripped: %q, %v", short.Output, err)
	}
}
