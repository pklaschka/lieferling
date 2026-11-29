package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/pklaschka/lieferling/internal/notes"
	"github.com/pklaschka/lieferling/internal/store"
)

// showNotes prints the release notes between the installed and the newest
// version, or of the last delivery when there is no update.
func showNotes(ctx context.Context, s *store.Store, repo string, out io.Writer) error {
	n, err := s.Notes(ctx, repo, "", "")
	if err != nil {
		return err
	}
	name := n.Repo
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	count := fmt.Sprintf("%d releases", len(n.Releases))
	if len(n.Releases) == 1 {
		count = "1 release"
	}
	if n.From != "" {
		fmt.Fprintf(out, "%s %s -> %s (%s)\n", name, n.From, n.To, count)
	} else {
		fmt.Fprintf(out, "%s %s\n", name, n.To)
	}
	for _, r := range n.Releases {
		fmt.Fprintln(out)
		head := r.Version
		if d := day(r.PublishedAt); d != "" {
			head += "  " + d
		}
		if r.Breaking {
			head += "  (looks breaking)"
		}
		fmt.Fprintln(out, head)
		body := notes.Text(r.Body)
		if body == "" {
			body = "(no notes)"
		}
		for _, l := range strings.Split(body, "\n") {
			fmt.Fprintln(out, strings.TrimRight("  "+l, " "))
		}
		if r.Cut {
			fmt.Fprintln(out, "  (cut short)")
		}
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, n.URL)
	return nil
}

// showHistory prints which versions this computer had of one app, or of
// every app on the list.
func showHistory(s *store.Store, repos []string, out io.Writer) error {
	all := len(repos) == 0
	if all {
		cfg, err := s.Config()
		if err != nil {
			return err
		}
		for _, a := range cfg.Apps {
			repos = append(repos, a.Repo)
		}
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "REPO\tVERSION\tFROM\tUNTIL\t")
	rows := 0
	for _, repo := range repos {
		h, err := s.History(repo)
		if err != nil {
			return err
		}
		if len(h) == 0 && !all {
			return fmt.Errorf("%s was not installed on this computer by Lieferling", repo)
		}
		for _, d := range h {
			until := day(d.Until)
			if d.Until == "" {
				until = "now"
			}
			from := day(d.From)
			if from == "" {
				from = "-"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t\n", repo, d.Version, from, until)
			rows++
		}
	}
	if rows == 0 {
		fmt.Fprintln(out, "Nothing installed by Lieferling on this computer yet.")
		return nil
	}
	return w.Flush()
}

// day turns an RFC 3339 time into its local date, "" for none.
func day(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return ""
	}
	return t.Local().Format(time.DateOnly)
}
