package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestNVDRecent(t *testing.T) {
	const feed = `{"format":"NVD_CVE","vulnerabilities":[
		{"cve":{"id":"CVE-2025-1111","published":"2025-03-01T10:00:00Z","vulnStatus":"Rejected","descriptions":[{"lang":"en","value":"Ignore"}]}},
		{"cve":{"id":"CVE-2025-2222","published":"2025-03-01T09:00:00+01:00","descriptions":[{"lang":"en","value":"Older report"}],
			"metrics":{"cvssMetricV2":[{"baseSeverity":"MEDIUM","cvssData":{"baseScore":5}}]}}},
		{"cve":{"id":"CVE-2025-33333","published":"2025-03-01T08:02:03.456","descriptions":[{"lang":"fr","value":"Titre"},{"lang":"en","value":" Test\n  bulletin "}],
			"metrics":{"cvssMetricV40":[{"cvssData":{"baseScore":9.2,"baseSeverity":"CRITICAL"}}],"cvssMetricV31":[{"cvssData":{"baseScore":7,"baseSeverity":"HIGH"}}]}}},
		{"cve":{"id":"CVE-2025-4444/extra","published":"2025-03-01T10:00:00Z","descriptions":[{"lang":"en","value":"Ignore"}]}}
	],"version":"2.0"}`
	items, err := parseNVD(strings.NewReader(feed))
	if err != nil || len(items) != 2 {
		t.Fatalf("parseNVD: %v, %v", items, err)
	}
	first := items[0]
	if first.ID != "CVE-2025-33333" || first.Title != "Test bulletin" || first.URL != "https://nvd.nist.gov/vuln/detail/CVE-2025-33333" ||
		first.Published != time.Date(2025, 3, 1, 8, 2, 3, 456000000, time.UTC) || first.Score != "9.2" || first.Severity != "CRITICAL" {
		t.Errorf("unexpected first headline: %+v", first)
	}
	if items[1].Severity != "MEDIUM" || items[1].Score != "5.0" {
		t.Errorf("unexpected v2 headline: %+v", items[1])
	}
}

func TestNVDLimitAndIncompleteFeed(t *testing.T) {
	var records []string
	for day := 1; day <= 27; day++ {
		records = append(records, fmt.Sprintf(`{"cve":{"id":"CVE-2025-%04d","published":"2025-03-%02dT12:00:00","descriptions":[{"lang":"en","value":"Sample"}]}}`, day, day))
	}
	feed := `{"vulnerabilities":[` + strings.Join(records, ",") + `]}`
	items, err := parseNVD(strings.NewReader(feed))
	if err != nil || len(items) != 24 || items[0].ID != "CVE-2025-0027" || items[23].ID != "CVE-2025-0004" || items[0].Score != "" {
		t.Fatalf("unexpected selection: %v, %v", items, err)
	}
	for _, bad := range []string{`{}`, `{"vulnerabilities":[]}`, feed[:len(feed)-1], feed + "{}", "not JSON"} {
		if _, err := parseNVD(strings.NewReader(bad)); err == nil {
			t.Error("accepted an invalid or incomplete feed")
		}
	}
}
