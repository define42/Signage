package main

import (
	"strings"
	"testing"
	"time"
)

func TestCISAAdvisories(t *testing.T) {
	const root = "https://raw.githubusercontent.com/cisagov/CSAF/develop/csaf_files/"
	const feed = `{"feed":{"entry":[
		{"id":"VA-1","title":"  New\n  bulletin ","published":"2025-03-01T10:00:00+01:00","content":{"src":"` + root + `IT/white/2025/va-1.json"}},
		{"id":"ICSA-2","title":"Second bulletin","published":"2025-03-01T09:10:00.123Z","content":{"src":"` + root + `OT/white/2025/icsa-2.json"}},
		{"id":"VA-3","title":"Ignore","published":"2025-03-01T10:00:00Z","content":{"src":"https://example.org/advisory.json"}}
	]}}`
	items, err := parseCISA(strings.NewReader(feed))
	if err != nil || len(items) != 2 {
		t.Fatalf("parseCISA: %v, %v", items, err)
	}
	if items[0].ID != "VA-1" || items[0].Title != "New bulletin" || items[0].URL != root+"IT/white/2025/va-1.json" ||
		items[0].Published != time.Date(2025, 3, 1, 9, 0, 0, 0, time.UTC) || items[1].ID != "ICSA-2" {
		t.Errorf("unexpected advisories: %+v", items)
	}
	for _, bad := range []string{`{}`, `{"feed":{"entry":[]}}`, feed[:len(feed)-1], feed + "{}", strings.ReplaceAll(feed, root, root+"../../")} {
		if _, err := parseCISA(strings.NewReader(bad)); err == nil {
			t.Error("accepted invalid CISA feed")
		}
	}
}
