package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestHookCommandAlwaysExits0(t *testing.T) {
	for _, tc := range []struct {
		dir   string
		stdin string
		args  []string
	}{
		{t.TempDir(), "", []string{"hook", "post-tool-use"}},
		{t.TempDir(), "not json", []string{"hook", "post-tool-use"}},
		{t.TempDir(), `{"cwd": "/nonexistent/dir"}`, []string{"hook", "post-tool-use"}},
		{t.TempDir(), "{}", []string{"hook", "no-such-hook"}},
		{t.TempDir(), `{"stop_hook_active": false}`, []string{"hook", "stop", "--block"}},
		{t.TempDir(), "{}", []string{"hook", "stop", "--no-such-flag"}},
		{t.TempDir(), "{}", []string{"hook"}},
	} {
		var out, errb bytes.Buffer
		code := runAt(context.Background(), tc.dir, tc.args, IO{In: strings.NewReader(tc.stdin), Out: &out, Err: &errb}, devBuild)
		if code != exitOK || out.Len() != 0 || errb.Len() != 0 {
			t.Errorf("%v with %q: exit %d, stdout %q, stderr %q", tc.args, tc.stdin, code, out.String(), errb.String())
		}
	}
}
