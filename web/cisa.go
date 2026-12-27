package main

import (
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
)

var cisaDocument = regexp.MustCompile(`^https://raw\.githubusercontent\.com/cisagov/CSAF/([a-zA-Z0-9_-]+/)*[a-zA-Z0-9_-]+\.json$`)

// CISA publishes both IT and OT advisories as CSAF feeds with this layout.
func parseCISA(r io.Reader) ([]briefItem, error) {
	var data struct {
		Feed struct {
			Entry []struct {
				ID, Title, Published string
				Content              struct{ Src string }
			}
		}
	}
	dec := json.NewDecoder(r)
	if err := dec.Decode(&data); err != nil {
		return nil, err
	}
	items := make([]briefItem, 0, len(data.Feed.Entry))
	for _, entry := range data.Feed.Entry {
		published, err := time.Parse(time.RFC3339Nano, entry.Published)
		title := strings.Join(strings.Fields(entry.Title), " ")
		id := strings.TrimSpace(entry.ID)
		if err != nil || title == "" || id == "" || !cisaDocument.MatchString(entry.Content.Src) {
			continue
		}
		items = append(items, briefItem{ID: id, Title: title, URL: entry.Content.Src, Published: published.UTC()})
	}
	if _, err := dec.Token(); err != io.EOF || len(items) == 0 {
		return nil, errors.New("invalid or empty CISA advisory feed")
	}
	return items, nil
}
