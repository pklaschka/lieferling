package state

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pklaschka/lieferling/internal/verify"
)

func TestHeld(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	var s State
	r := verify.Report{Version: "1.0", Verdict: verify.Held, Summary: "text", Checks: []verify.Check{{ID: verify.CheckSynced, Result: verify.Fail, Code: "mismatch", Text: "text"}}}
	s.Hold("Owner/App", r)
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := s.HeldFor("owner/app")
	if !ok || got.Version != "1.0" || got.Verdict != verify.Held || len(got.Checks) != 1 {
		t.Fatalf("HeldFor = %+v, %v", got, ok)
	}
	if got.Summary != "" || got.Checks[0].Text != "" {
		t.Errorf("text was stored: %+v", got)
	}
	s.Set("owner/app", Installed{Version: "0.9"})
	s.Delete("owner/app")
	if _, ok := s.HeldFor("owner/app"); ok {
		t.Error("Delete kept the held report")
	}
}

func TestOldState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte(`{"apps":{"a/b":{"version":"1.0","path":"/Applications/B.app"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if in, ok := s.Get("a/b"); !ok || in.Customs != nil {
		t.Errorf("old state: %+v %v", in, ok)
	}
	if _, ok := s.HeldFor("a/b"); ok {
		t.Error("held in old state")
	}
}

func TestHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte(`{"apps":{"a/b":{"version":"1.0","tag":"v1.0","installedAt":"2026-10-01T10:00:00Z"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	h := s.HistoryOf("A/B")
	if len(h) != 1 || h[0].Version != "1.0" || h[0].At.IsZero() {
		t.Fatalf("seeded history: %+v", h)
	}
	s.Deliver("a/b", Delivery{Version: "1.1", Tag: "v1.1", At: time.Now()})
	s.Deliver("a/b", Delivery{Version: "1.1", Tag: "v1.1", At: time.Now()}) // reinstall
	if h := s.HistoryOf("a/b"); len(h) != 2 || h[0].Version != "1.1" || h[1].Version != "1.0" {
		t.Fatalf("history after update: %+v", h)
	}
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	if s, err = Load(path); err != nil || len(s.HistoryOf("a/b")) != 2 {
		t.Fatalf("round trip: %+v %v", s.HistoryOf("a/b"), err)
	}
	for i := range 30 {
		s.Deliver("a/b", Delivery{Version: fmt.Sprint("2.", i), Tag: fmt.Sprint("v2.", i)})
	}
	if h := s.HistoryOf("a/b"); len(h) != historyLimit || h[0].Version != "2.29" {
		t.Errorf("capped history: %d entries, newest %s", len(h), h[0].Version)
	}
	s.Delete("a/b")
	if h := s.HistoryOf("a/b"); len(h) != 0 {
		t.Errorf("Delete kept the history: %+v", h)
	}
}
