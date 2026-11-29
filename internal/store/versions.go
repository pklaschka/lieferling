package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/pklaschka/lieferling/internal/forge"
	"github.com/pklaschka/lieferling/internal/pick"
	"github.com/pklaschka/lieferling/internal/state"
)

// Version is one release of an app, as the dialog »Andere Version
// installieren« lists it.
type Version struct {
	Version     string `json:"version"`
	Tag         string `json:"tag"`
	PublishedAt string `json:"publishedAt"` // RFC 3339, "" when the forge gives none
	Prerelease  bool   `json:"prerelease"`
	// Installable is false when the release has no package for this computer.
	Installable bool `json:"installable"`
	// Installed marks the version installed here by Lieferling.
	Installed bool `json:"installed"`
}

// Versions lists the releases of repo, newest first, whatever the app's
// channel: the ones the forge returns in one page (the newest 30). Drafts
// are left out.
func (s *Store) Versions(ctx context.Context, repo string) ([]Version, error) {
	repo, err := NormalizeRepo(repo)
	if err != nil {
		return nil, err
	}
	releases, err := s.Forge.Releases(ctx, repo)
	if err != nil {
		return nil, err
	}
	st, err := state.Load(s.StatePath)
	if err != nil {
		return nil, err
	}
	in, installed := st.Get(repo)
	out := []Version{}
	for _, r := range releases {
		if r.Draft {
			continue
		}
		v := Version{Version: pick.Version(r.TagName), Tag: r.TagName, Prerelease: r.Prerelease}
		if !r.PublishedAt.IsZero() {
			v.PublishedAt = r.PublishedAt.Format(time.RFC3339)
		}
		_, v.Installable = pick.Asset(r.Assets, s.GOOS, s.GOARCH)
		v.Installed = installed && (in.Tag == r.TagName || in.Tag == "" && in.Version == v.Version)
		out = append(out, v)
	}
	return out, nil
}

// SplitVersion splits "repo@version" as the command line takes it. An @
// that belongs to the repository (git@host:owner/name) is not a version.
func SplitVersion(arg string) (repo, version string) {
	i := strings.LastIndex(arg, "@")
	if i < 0 || strings.ContainsAny(arg[i+1:], "/:") {
		return arg, ""
	}
	return arg[:i], arg[i+1:]
}

// chosen picks the release of the given version and its asset for this
// computer.
func (s *Store) chosen(ctx context.Context, repo, version string) (forge.Release, forge.Asset, error) {
	releases, err := s.Forge.Releases(ctx, repo)
	if err != nil {
		return forge.Release{}, forge.Asset{}, err
	}
	rel, ok := pick.ByVersion(releases, version)
	if !ok {
		return forge.Release{}, forge.Asset{}, fmt.Errorf("%s has no version %s (only the newest 30 can be installed)", repo, version)
	}
	asset, ok := pick.Asset(rel.Assets, s.GOOS, s.GOARCH)
	if !ok {
		return forge.Release{}, forge.Asset{}, fmt.Errorf("release %s of %s has nothing to install on %s/%s", rel.TagName, repo, s.GOOS, s.GOARCH)
	}
	return rel, asset, nil
}
