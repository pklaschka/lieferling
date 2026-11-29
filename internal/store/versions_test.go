package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pklaschka/lieferling/internal/forge"
	"github.com/pklaschka/lieferling/internal/verify"
)

func versionReleases() map[string][]forge.Release {
	day := func(d int) time.Time { return time.Date(2026, 11, d, 9, 0, 0, 0, time.UTC) }
	return map[string][]forge.Release{"me/demo": {
		{TagName: "v2.0.0", Draft: true, Assets: []forge.Asset{{Name: "Demo-2.0.0-arm64.dmg"}}},
		{TagName: "v1.6.2", PublishedAt: day(12), Assets: []forge.Asset{{Name: "Demo-1.6.2-arm64.dmg"}}},
		{TagName: "v1.5.0-rc.1", Prerelease: true, PublishedAt: day(5), Assets: []forge.Asset{{Name: "Demo-1.5.0-rc.1-arm64.dmg"}}},
		{TagName: "v1.4.0", PublishedAt: day(3), Assets: []forge.Asset{{Name: "Demo-1.4.0-arm64.dmg"}}},
		{TagName: "v1.3.0", PublishedAt: day(1), Assets: []forge.Asset{{Name: "Demo-1.3.0-win-x64.exe"}}},
	}}
}

func TestInstallOtherVersion(t *testing.T) {
	s, fi := newTestStore(t, versionReleases())
	ctx := context.Background()
	if _, err := s.Install(ctx, "me/demo", nil); err != nil {
		t.Fatal(err)
	}

	vs, err := s.Versions(ctx, "me/demo")
	if err != nil {
		t.Fatal(err)
	}
	want := []Version{
		{Version: "1.6.2", Tag: "v1.6.2", PublishedAt: "2026-11-12T09:00:00Z", Installable: true, Installed: true},
		{Version: "1.5.0-rc.1", Tag: "v1.5.0-rc.1", PublishedAt: "2026-11-05T09:00:00Z", Prerelease: true, Installable: true},
		{Version: "1.4.0", Tag: "v1.4.0", PublishedAt: "2026-11-03T09:00:00Z", Installable: true},
		{Version: "1.3.0", Tag: "v1.3.0", PublishedAt: "2026-11-01T09:00:00Z"},
	}
	if len(vs) != len(want) {
		t.Fatalf("versions = %+v", vs)
	}
	for i := range want {
		if vs[i] != want[i] {
			t.Errorf("versions[%d] = %+v, want %+v", i, vs[i], want[i])
		}
	}

	// back to an older version: the newest is offered again as an update
	st, err := s.InstallAccepting(ctx, "me/demo", Accept{Version: "1.4.0"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st.Installed != "1.4.0" || st.Latest != "1.6.2" || !st.UpdateAvailable || fi.installed["Demo-1.4.0-arm64.dmg"] == "" {
		t.Errorf("after 1.4.0: %+v", st)
	}
	if st.Customs == nil || !st.Customs.Chosen {
		t.Errorf("report does not say the version was chosen: %+v", st.Customs)
	}
	if vs, _ := s.Versions(ctx, "me/demo"); !vs[2].Installed || vs[0].Installed {
		t.Errorf("installed mark: %+v", vs)
	}

	// a pre-release, although the app follows stable releases
	if st, err := s.InstallAccepting(ctx, "me/demo", Accept{Version: "v1.5.0-rc.1"}, nil); err != nil || st.Installed != "1.5.0-rc.1" || st.Channel != "stable" {
		t.Errorf("pre-release: %+v %v", st, err)
	}

	if _, err := s.InstallAccepting(ctx, "me/demo", Accept{Version: "1.3.0"}, nil); err == nil {
		t.Error("installed a release without a package for this Mac")
	}
	if _, err := s.InstallAccepting(ctx, "me/demo", Accept{Version: "2.0.0"}, nil); err == nil {
		t.Error("installed a draft")
	}
	if _, err := s.InstallAccepting(ctx, "me/demo", Accept{Version: "9.9.9"}, nil); err == nil {
		t.Error("installed a version that does not exist")
	}
}

// A chosen version that customs stops shows on the row although it is not
// the newest, and accepting its sender installs that version.
func TestChosenVersionHeldAndAccepted(t *testing.T) {
	s, fi := newTestStore(t, versionReleases())
	ctx := context.Background()
	fi.identity = senderA
	if _, err := s.Install(ctx, "me/demo", nil); err != nil {
		t.Fatal(err)
	}
	fi.identity = senderB
	st, err := s.InstallAccepting(ctx, "me/demo", Accept{Version: "1.4.0"}, nil)
	if !errors.Is(err, verify.ErrAsk) {
		t.Fatalf("err = %v", err)
	}
	if st.Customs == nil || st.Customs.Version != "1.4.0" || st.Customs.Verdict != verify.Ask {
		t.Fatalf("held report not shown: %+v", st.Customs)
	}
	if list, _ := s.List(ctx); list[0].Customs == nil || list[0].Customs.Version != "1.4.0" {
		t.Errorf("list lost the held report: %+v", list[0].Customs)
	}
	st, err = s.AcceptSender(ctx, "me/demo", nil)
	if err != nil || st.Installed != "1.4.0" {
		t.Errorf("accept: %+v %v", st, err)
	}
}

func TestSplitVersion(t *testing.T) {
	cases := []struct{ in, repo, version string }{
		{"me/demo", "me/demo", ""},
		{"me/demo@1.4.0", "me/demo", "1.4.0"},
		{"codeberg.org/zuri/werkbank@v2.0.0-rc.1", "codeberg.org/zuri/werkbank", "v2.0.0-rc.1"},
		{"git@github.com:me/demo.git", "git@github.com:me/demo.git", ""},
		{"git@github.com:me/demo.git@1.4.0", "git@github.com:me/demo.git", "1.4.0"},
		{"https://github.com/me/demo@1.4.0", "https://github.com/me/demo", "1.4.0"},
	}
	for _, c := range cases {
		if r, v := SplitVersion(c.in); r != c.repo || v != c.version {
			t.Errorf("SplitVersion(%q) = %q, %q", c.in, r, v)
		}
	}
}
