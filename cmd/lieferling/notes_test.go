package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestNotesAndHistory(t *testing.T) {
	tag, digest := "v1.0.0", ""
	s, _ := customsStore(t, &tag, &digest)
	ctx := context.Background()
	var out bytes.Buffer
	if err := run(ctx, s, []string{"install", "me/demo"}, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	tag = "v2.0.0"
	out.Reset()
	if err := run(ctx, s, []string{"notes", "me/demo"}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"demo 1.0.0 -> 2.0.0 (1 release)", "2.0.0  (looks breaking)", "  (no notes)", "https://github.com/me/demo/releases"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("notes lack %q:\n%s", want, out.String())
		}
	}
	if err := run(ctx, s, []string{"update"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run(ctx, s, []string{"history"}, &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 || !strings.Contains(lines[1], "2.0.0") || !strings.HasSuffix(strings.TrimSpace(lines[1]), "now") || !strings.Contains(lines[2], "1.0.0") {
		t.Errorf("history:\n%s", out.String())
	}
	if err := run(ctx, s, []string{"history", "me/other"}, &out); err == nil {
		t.Error("history of an app never installed")
	}
	if err := run(ctx, s, []string{"notes"}, &out); !errors.Is(err, errUsage) {
		t.Errorf("notes without repo: %v", err)
	}
}
