package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestInstallVersion(t *testing.T) {
	tag, digest := "v2.0.0", ""
	s, _ := customsStore(t, &tag, &digest)
	ctx := context.Background()
	var out bytes.Buffer
	if err := run(ctx, s, []string{"install", "me/demo@2.0.0"}, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "Installed Demo 2.0.0") {
		t.Errorf("out = %s", out.String())
	}
	if err := run(ctx, s, []string{"install", "me/demo@1.0.0"}, &out); err == nil || !strings.Contains(err.Error(), "has no release 1.0.0") {
		t.Errorf("missing version: %v", err)
	}
	// the version is not part of the repository on the list
	list, _ := s.List(ctx)
	if len(list) != 1 || list[0].Repo != "me/demo" {
		t.Errorf("list = %+v", list)
	}
}
