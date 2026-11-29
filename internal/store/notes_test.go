package store

import (
	"context"
	"testing"
)

func TestNotesAndHistory(t *testing.T) {
	releases := versionReleases()
	releases["me/demo"][1].Body = "- feat!: neues Projektformat"
	releases["me/demo"][3].Body = "Erste Version"
	s, _ := newTestStore(t, releases)
	ctx := context.Background()
	if _, err := s.InstallAccepting(ctx, "me/demo", Accept{Version: "1.4.0"}, nil); err != nil {
		t.Fatal(err)
	}

	list, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st := list[0]; !st.UpdateAvailable || st.ReleasesBehind != 1 || !st.Breaking || st.DeliveredAt == "" || st.Previous != "" {
		t.Errorf("status with update: behind %d, breaking %v, delivered %q, previous %q", st.ReleasesBehind, st.Breaking, st.DeliveredAt, st.Previous)
	}
	n, err := s.Notes(ctx, "me/demo", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if n.From != "1.4.0" || n.To != "1.6.2" || len(n.Releases) != 1 || !n.Releases[0].Breaking || len(n.Releases[0].Body) != 1 {
		t.Errorf("pending notes: %+v", n)
	}
	if len(n.History) != 1 || n.History[0].Version != "1.4.0" || n.History[0].Until != "" {
		t.Errorf("history before update: %+v", n.History)
	}

	if _, err := s.Install(ctx, "me/demo", nil); err != nil {
		t.Fatal(err)
	}
	list, _ = s.List(ctx)
	if st := list[0]; st.UpdateAvailable || st.ReleasesBehind != 0 || st.Previous != "1.4.0" || st.DeliveredAt == "" {
		t.Errorf("status after update: %+v", st)
	}
	n, err = s.Notes(ctx, "me/demo", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if n.From != "1.4.0" || n.To != "1.6.2" || len(n.Releases) != 1 {
		t.Errorf("delivered notes: %+v", n)
	}
	h, err := s.History("me/demo")
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 2 || h[0].Version != "1.6.2" || h[0].Until != "" || h[1].Version != "1.4.0" || h[1].Until != h[0].From {
		t.Errorf("history: %+v", h)
	}

	// an explicit range, as the window asks for it
	n, err = s.Notes(ctx, "me/demo", "1.3.0", "1.6.2")
	if err != nil || len(n.Releases) != 2 || n.Releases[1].Version != "1.4.0" || n.URL != "https://github.com/me/demo/releases" {
		t.Errorf("range: %+v %v", n, err)
	}

	if err := s.Remove(ctx, "me/demo", false); err == nil {
		if h, _ := s.History("me/demo"); len(h) != 0 {
			t.Errorf("history after remove: %+v", h)
		}
	}
}
