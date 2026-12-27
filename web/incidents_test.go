package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestIncidentSelection(t *testing.T) {
	rss := `<rss xmlns:dc="urn:dc"><channel>
	<item><title>[Sponsored] Ransomware response</title></item>
	<item><title>Bank attack</title><category>Sponsored</category></item>
	<item><title>Malware detection</title><dc:creator>BleepingComputer Deals</dc:creator></item>
	<item><title>Ransomware protection</title><description>Register now for our webinar</description></item>
	<item><title>Prevent phishing</title><link>https://example.org/deals/protection</link></item>
	<item><title>A new software release</title></item>
	<item><title>State-sponsored hackers disrupt services</title><link>javascript:void(0)</link></item>
	<item><title>CVE-2025-1234 exploited in attacks</title><link>https://example.org/news</link></item>
	</channel></rss>`
	got, err := parseRSS(strings.NewReader(rss), sources[1])
	if err != nil || len(got) != 2 || got[0].URL != "" || !strings.HasPrefix(got[0].Title, "State-sponsored") ||
		got[1].Title != "CVE-2025-1234 exploited in attacks" || got[1].Publisher != "BleepingComputer" {
		t.Fatalf("unexpected incident selection: %+v, %v", got, err)
	}
}

func TestFilteredNewsIsNotAnOutage(t *testing.T) {
	rss := `<rss><channel><item><title>[Sponsored] Ransomware response</title></item></channel></rss>`
	if got, err := parseRSS(strings.NewReader(rss), sources[2]); err != nil || len(got) != 0 {
		t.Fatalf("expected a valid empty edition: %+v, %v", got, err)
	}
	if _, err := parseRSS(strings.NewReader("<html>Unavailable</html>"), sources[2]); err == nil {
		t.Error("accepted a non-feed response")
	}
}

func TestMergeIncidents(t *testing.T) {
	now := time.Now().UTC()
	older := now.Add(-time.Hour)
	first := []briefItem{
		{Title: "Clinic reports breach", URL: "https://example.org/article/?utm_source=rss#read", Published: older},
		{Title: "New malware in shipping apps!", Published: older},
		{Title: "Ransomware shuts down Riverton hospital", Publisher: "First", Published: older,
			summary: "Riverton hospital suspended patient appointments after ransomware disrupted emergency services."},
	}
	second := []briefItem{
		{Title: "New malware in shipping apps", Published: now},
		{Title: "Clinic confirms breach", URL: "https://example.org/article", Published: now},
		{Title: "Hospital in Riverton hit by ransomware", Publisher: "Second", Published: now,
			summary: "Emergency services disrupted and patient appointments suspended at the hospital in Riverton."},
		{Title: "Different clinic reports breach", URL: "https://example.org/article?id=2", Published: older},
	}
	got := mergeIncidents(first, second)
	if len(got) != 4 || got[0] != second[0] || got[1] != second[1] || got[2] != second[2] || got[3] != second[3] {
		t.Fatalf("expected newest copies, stable ties and distinct stories: %+v", got)
	}
	first[2].Published = now.Add(-72 * time.Hour)
	if got := mergeIncidents(first, second); len(got) != 5 {
		t.Errorf("dropped a separate older incident: %+v", got)
	}
}

func TestIncidentLimitAfterMerge(t *testing.T) {
	var items []briefItem
	for i := 0; i < 30; i++ {
		items = append(items, briefItem{Title: fmt.Sprintf("Incident %d", i), Published: time.Unix(int64(i), 0)})
	}
	got := mergeIncidents(items, items)
	if len(got) != 24 || got[0].Title != "Incident 29" || got[23].Title != "Incident 6" || items[0].Title != "Incident 0" {
		t.Fatalf("expected the 24 newest unique reports without mutating the cache: %+v", got)
	}
}
