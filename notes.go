package main

import (
	"context"
	"log"

	"github.com/pklaschka/lieferling/internal/notes"
	"github.com/pklaschka/lieferling/internal/store"
)

// DeliveryNote returns the delivery note of an app: the release notes after
// from up to to, and the versions this Mac had. With from and to empty the
// store picks the range: the pending update, else the last delivery.
func (s *AppService) DeliveryNote(ctx context.Context, repo, from, to string) (store.Notes, error) {
	n, err := s.store.Notes(ctx, repo, from, to)
	if err != nil {
		return store.Notes{}, translate(err)
	}
	return n, nil
}

// teaser is the first line of the notes of an app's pending update, for the
// notification; "" when there is none or the notes cannot be read.
func (s *AppService) teaser(ctx context.Context, repo string) string {
	n, err := s.store.Notes(ctx, repo, "", "")
	if err != nil {
		log.Println("notes for the notification:", err)
		return ""
	}
	if len(n.Releases) == 0 {
		return ""
	}
	return notes.Teaser(n.Releases[0].Body)
}
