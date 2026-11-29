package store

import (
	"context"
	"time"

	"github.com/pklaschka/lieferling/internal/config"
	"github.com/pklaschka/lieferling/internal/forge"
	"github.com/pklaschka/lieferling/internal/notes"
	"github.com/pklaschka/lieferling/internal/pick"
	"github.com/pklaschka/lieferling/internal/state"
)

// Delivery is one version this computer had, as the »Sendungsverlauf« shows
// it.
type Delivery struct {
	Version string `json:"version"`
	Tag     string `json:"tag"`
	From    string `json:"from"`  // RFC 3339, "" when not known
	Until   string `json:"until"` // RFC 3339, "" for the version installed now
}

// Notes is the delivery note of one app: the releases after From up to To
// with their notes, and the history of this computer.
type Notes struct {
	Repo string `json:"repo"`
	From string `json:"from"` // exclusive; "" when there was nothing before
	To   string `json:"to"`
	// Releases are newest first.
	Releases []notes.Release `json:"releases"`
	// URL is the page of the one release, or the repository's releases.
	URL     string     `json:"url"`
	History []Delivery `json:"history"` // newest first
}

// Notes describes the releases after from up to to. With both empty it
// picks the range itself: installed to newest when there is an update, else
// the version before to the installed one, else the newest release alone.
func (s *Store) Notes(ctx context.Context, repo, from, to string) (Notes, error) {
	repo, err := NormalizeRepo(repo)
	if err != nil {
		return Notes{}, err
	}
	r, _ := forge.ParseRepo(repo)
	app, err := s.appFor(repo)
	if err != nil {
		return Notes{}, err
	}
	channel := app.Channel
	if channel == "" {
		channel = pick.Stable
	}
	st, err := state.Load(s.StatePath)
	if err != nil {
		return Notes{}, err
	}
	releases, err := s.Forge.Releases(ctx, repo)
	if err != nil {
		return Notes{}, err
	}
	if from == "" && to == "" {
		from, to = s.noteRange(app, st, releases, channel)
	}
	out := Notes{
		Repo: repo, From: from, To: to,
		Releases: notes.Describe(releases, from, to, channel, r),
		URL:      r.WebURL() + "/releases",
		History:  history(st, repo),
	}
	if len(out.Releases) == 1 && out.Releases[0].URL != "" {
		out.URL = out.Releases[0].URL
	}
	return out, nil
}

func (s *Store) noteRange(app config.App, st state.State, releases []forge.Release, channel string) (from, to string) {
	installed := ""
	if in, ok := st.Get(app.Repo); ok {
		installed = in.Version
	} else if v, _ := s.Installer.InstalledVersion(app.AppName); v != "" {
		installed = v
	}
	latest := ""
	if rel, ok := pick.Release(releases, channel); ok {
		latest = pick.Version(rel.TagName)
	}
	switch {
	case installed != "" && pick.Newer(latest, installed):
		return installed, latest
	case installed != "":
		_, previous := delivered(st, app.Repo)
		return previous, installed
	}
	return "", latest
}

// History returns the versions this computer had of repo, newest first.
func (s *Store) History(repo string) ([]Delivery, error) {
	repo, err := NormalizeRepo(repo)
	if err != nil {
		return nil, err
	}
	st, err := state.Load(s.StatePath)
	if err != nil {
		return nil, err
	}
	return history(st, repo), nil
}

func history(st state.State, repo string) []Delivery {
	h := st.HistoryOf(repo)
	out := make([]Delivery, len(h))
	until := ""
	for i, d := range h {
		out[i] = Delivery{Version: d.Version, Tag: d.Tag, Until: until}
		if !d.At.IsZero() {
			out[i].From = d.At.Format(time.RFC3339)
		}
		until = out[i].From
	}
	return out
}

// delivered tells when the installed version arrived and which version it
// replaced, from the two newest entries of the history.
func delivered(st state.State, repo string) (at, previous string) {
	h := st.HistoryOf(repo)
	if len(h) == 0 {
		return "", ""
	}
	if !h[0].At.IsZero() {
		at = h[0].At.Format(time.RFC3339)
	}
	if len(h) > 1 {
		previous = h[1].Version
	}
	return at, previous
}
