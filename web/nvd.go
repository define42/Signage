package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

var nvdID = regexp.MustCompile(`^CVE-[0-9]{4}-[0-9]{4,}$`)

type nvdRecord struct {
	ID, Published, VulnStatus string
	Descriptions              []struct{ Lang, Value string }
	Metrics                   map[string][]struct {
		BaseSeverity string // CVSS v2
		CVSSData     struct {
			BaseScore    *float64
			BaseSeverity string
		}
	}
}

func (c *nvdRecord) headline() (briefItem, bool) {
	if !nvdID.MatchString(c.ID) || strings.EqualFold(c.VulnStatus, "Rejected") {
		return briefItem{}, false
	}
	published, err := time.Parse(time.RFC3339Nano, c.Published)
	if err != nil {
		// The NVD JSON feed uses UTC timestamps without a zone suffix.
		published, err = time.Parse("2006-01-02T15:04:05", c.Published)
		if err != nil {
			return briefItem{}, false
		}
	}
	item := briefItem{ID: c.ID, URL: "https://nvd.nist.gov/vuln/detail/" + c.ID, Published: published.UTC()}
	for _, d := range c.Descriptions {
		if d.Lang == "en" && strings.TrimSpace(d.Value) != "" {
			item.Title = strings.Join(strings.Fields(d.Value), " ")
			break
		}
	}
	if item.Title == "" {
		return briefItem{}, false
	}
	for _, version := range []string{"cvssMetricV40", "cvssMetricV31", "cvssMetricV30", "cvssMetricV2"} {
		for _, metric := range c.Metrics[version] {
			score := metric.CVSSData.BaseScore
			if score == nil || *score < 0 || *score > 10 {
				continue
			}
			item.Score = fmt.Sprintf("%.1f", *score)
			severity := metric.CVSSData.BaseSeverity
			if severity == "" {
				severity = metric.BaseSeverity
			}
			switch level := strings.ToUpper(severity); level {
			case "CRITICAL", "HIGH", "MEDIUM", "LOW":
				item.Severity = level
			}
			return item, true
		}
	}
	return item, true
}

// The recent feed can contain thousands of records in oldest-first order.
// Decode one at a time and retain only the newest headlines.
func parseNVD(r io.Reader) ([]briefItem, error) {
	const limit = 24
	invalid := errors.New("invalid or empty NVD recent feed")
	dec := json.NewDecoder(r)
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, invalid
	}
	items := make([]briefItem, 0, limit+1)
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, err
		}
		if key != "vulnerabilities" {
			var metadata json.RawMessage
			if err := dec.Decode(&metadata); err != nil {
				return nil, err
			}
			continue
		}
		if t, err := dec.Token(); err != nil || t != json.Delim('[') {
			return nil, invalid
		}
		for dec.More() {
			var row struct{ CVE nvdRecord }
			if err := dec.Decode(&row); err != nil {
				return nil, err
			}
			if item, ok := row.CVE.headline(); ok {
				pos := sort.Search(len(items), func(i int) bool { return item.Published.After(items[i].Published) })
				if pos < limit {
					items = slices.Insert(items, pos, item)
					items = items[:min(len(items), limit)]
				}
			}
		}
		if _, err := dec.Token(); err != nil { // ]
			return nil, err
		}
	}
	if _, err := dec.Token(); err != nil { // }
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF || len(items) == 0 {
		return nil, invalid
	}
	return items, nil
}
