package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testRSS = `<rss><channel><item>
<title>CVE-2025-1234 - Product security update</title>
<link>https://cvefeed.io/example</link>
<description>
  &lt;strong&gt;CVE ID :&lt;/strong&gt;CVE-2025-1234&lt;br /&gt;
  &lt;strong&gt;Published :&lt;/strong&gt; March 8, 2025&lt;br /&gt;
  &lt;strong&gt;Description :&lt;/strong&gt;Versions &amp;lt; 2.0 may lose data.&lt;br /&gt;
  &lt;strong&gt;Severity:&lt;/strong&gt; 9.1 | CRITICAL&lt;br /&gt;
  Visit the link for more details.
</description>
<pubDate>Sat, 08 Mar 2025 13:15:00 +0100</pubDate>
</item><item><title><![CDATA[Second &amp; final]]></title><link>javascript:void(0)</link></item></channel></rss>`

func TestParseRSS(t *testing.T) {
	items, err := parseRSS(strings.NewReader(testRSS), sources[0])
	if err != nil || len(items) != 2 {
		t.Fatalf("got %v, %v", items, err)
	}
	if items[0] != (briefItem{ID: "CVE-2025-1234", Title: "Product security update", Score: "9.1", Severity: "CRITICAL",
		Description: "Versions < 2.0 may lose data.", URL: "https://cvefeed.io/example",
		Published: time.Date(2025, 3, 8, 12, 15, 0, 0, time.UTC)}) {
		t.Errorf("unexpected CVE: %+v", items[0])
	}
	if items[1].Title != "Second & final" || items[1].URL != "" || items[1].Score != "" {
		t.Errorf("unexpected news: %+v", items[1])
	}
	rdf := `<rdf:RDF xmlns:rdf="urn:rdf" xmlns:dc="urn:dc"><item><title>CVE-2025-4567</title>
		<description>Example bulletin</description><dc:date>2025-01-02T03:04:05Z</dc:date></item></rdf:RDF>`
	items, err = parseRSS(strings.NewReader(rdf), sources[0])
	if err != nil || len(items) != 1 || items[0].Title != "Example bulletin" || items[0].Description != "" || items[0].Published.Hour() != 3 {
		t.Fatalf("RDF: %+v, %v", items, err)
	}
	for _, bad := range []string{"<html>Unavailable</html>", "<rss><channel/></rss>", "<rss><item>"} {
		if _, err := parseRSS(strings.NewReader(bad), sources[0]); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestCVEDescription(t *testing.T) {
	const title = "Product security update"
	for _, tt := range []struct{ text, want string }{
		{"Affects versions before 2.0.", "Affects versions before 2.0."},
		{"Description: " + title + " - Fixed in 2.0. Visit the link for more details.", "Fixed in 2.0."},
		{"Description : " + title + " Severity : 8.0 | HIGH", ""},
		{"CVE ID : CVE-2025-1234 Published : March 8 Severity: 8.0 | HIGH", ""},
		{"Severity: 8.0 | HIGH", ""},
	} {
		if got := cveDescription(tt.text, title); got != tt.want {
			t.Errorf("cveDescription(%q) = %q, want %q", tt.text, got, tt.want)
		}
	}
}

type feedTransport func(*http.Request) (int, string)

func (f feedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	code, body := f(req)
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: req}, nil
}

func briefingRSS(req *http.Request) (int, string) {
	switch req.URL.Host {
	case "cvefeed.io":
		return 200, testRSS
	case "www.bleepingcomputer.com":
		return 200, `<rss><channel><item>
			<title>Hospital confirms ransomware attack</title>
			<link>https://www.bleepingcomputer.com/news/security/hospital-attack/</link>
			<pubDate>Thu, 10 Sep 2026 10:30:00 +0000</pubDate>
		</item></channel></rss>`
	case "feeds.feedburner.com":
		return 200, `<rss><channel><item>
			<title>Bank reports data breach affecting customers</title>
			<link>https://thehackernews.com/2026/09/bank-breach.html</link>
			<pubDate>Thu, 10 Sep 2026 14:15:00 +0200</pubDate>
		</item></channel></rss>`
	}
	return 404, ""
}

func TestFeedRequests(t *testing.T) {
	want := []string{
		"https://cvefeed.io/rssfeed/severity/high.xml",
		"https://www.bleepingcomputer.com/feed/",
		"https://feeds.feedburner.com/TheHackersNews",
	}
	var got []string
	c := newFeedCache()
	c.client.Transport = feedTransport(func(req *http.Request) (int, string) {
		got = append(got, req.URL.String())
		return http.StatusServiceUnavailable, "" // Failures must not trigger other downloads.
	})
	for i := range sources {
		c.refresh(i)
	}
	if !slices.Equal(got, want) {
		t.Errorf("feed requests = %v, want %v", got, want)
	}
}

func TestSharedRefreshAndRecovery(t *testing.T) {
	c := newFeedCache()
	var calls atomic.Int32
	var offline atomic.Bool
	c.client.Transport = feedTransport(func(req *http.Request) (int, string) {
		calls.Add(1)
		if offline.Load() {
			return 503, ""
		}
		return briefingRSS(req)
	})
	now := time.Now()
	// Repeated requests from multiple kiosks must not trigger extra downloads.
	for i := 0; i < 10; i++ {
		c.snapshot(now)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		panels := c.snapshot(now)
		if panels[0].Online == 1 && panels[1].Online == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for shared refresh")
		}
		time.Sleep(time.Millisecond)
	}
	if int(calls.Load()) != len(sources) {
		t.Fatalf("%d downloads", calls.Load())
	}
	first := c.snapshot(now)[0]
	offline.Store(true)
	c.refresh(0)
	stale := c.snapshot(now)[0]
	if !stale.Failed || stale.Updated != first.Updated || !slices.Equal(stale.Items, first.Items) {
		t.Errorf("lost cached entry: %+v", stale)
	}
	offline.Store(false)
	c.refresh(0)
	if c.snapshot(now)[0].Failed {
		t.Error("not recovered")
	}
}

func TestIndependentNewsRefresh(t *testing.T) {
	c := newFeedCache()
	c.client.Transport = feedTransport(briefingRSS)
	now := time.Now()
	for i := range sources {
		c.next[i] = now.Add(time.Hour)
		c.refresh(i)
	}
	initial := c.snapshot(now)[1]
	if initial.Failed || initial.Online != 2 || initial.Total != 2 || len(initial.Items) != 2 ||
		initial.Items[0].Publisher != "The Hacker News" || initial.Items[1].Publisher != "BleepingComputer" {
		t.Fatalf("expected newest incident first across publishers: %+v", initial)
	}

	c.client.Transport = feedTransport(func(req *http.Request) (int, string) {
		if req.URL.Host == "www.bleepingcomputer.com" {
			return 503, ""
		}
		code, rss := briefingRSS(req)
		return code, strings.Replace(rss, "Bank reports", "Airline reports", 1)
	})
	c.refresh(1)
	c.refresh(2)
	partial := c.snapshot(now)[1]
	if !partial.Failed || partial.Online != 1 || partial.Total != 2 || len(partial.Items) != 2 ||
		!strings.Contains(partial.Items[0].Title, "Airline") || partial.Items[1].Title != initial.Items[1].Title {
		t.Fatalf("expected fresh and cached incidents: %+v", partial)
	}

	c.client.Transport = feedTransport(briefingRSS)
	c.refresh(1)
	recovered := c.snapshot(now)[1]
	if recovered.Failed || recovered.Online != 2 || len(recovered.Items) != 2 || recovered.Items[0] != partial.Items[0] {
		t.Fatalf("recovering one source changed the other publisher: %+v", recovered)
	}
}

func TestBriefingColumns(t *testing.T) {
	s := testServer(t)
	s.feeds = newFeedCache()
	s.feeds.client.Transport = feedTransport(briefingRSS)
	for i := range sources {
		s.feeds.next[i] = time.Now().Add(time.Hour)
		s.feeds.refresh(i)
	}

	page := request(s, "GET", "/screen/1/").Body.String()
	high, news, ok := strings.Cut(page, `<section class="news"`)
	if !ok || !strings.Contains(high, `<section class="high"`) || !strings.Contains(high, "Product security update") {
		t.Fatal("expected High & critical followed by Security incidents")
	}
	if strings.Count(page, "<button") != 1 || !strings.Contains(page, `aria-label="Pause scrolling"`) ||
		strings.Contains(page, `id="page"`) || strings.Contains(page, "data-size=") {
		t.Error("expected one pause control and no pagination")
	}
	_, afterTitle, _ := strings.Cut(high, "Product security update")
	row, _, _ := strings.Cut(afterTitle, "</li>")
	if !strings.Contains(row, `<p class="description">Versions &lt; 2.0 may lose data.</p>`) ||
		strings.Count(page, `class="description"`) != 1 {
		t.Error("expected a single escaped description below the first CVE title")
	}
	for _, text := range []string{"The Hacker News", "Bank reports data breach", "10 Sep · 12:15",
		"BleepingComputer", "Hospital confirms ransomware attack", "10 Sep · 10:30"} {
		if !strings.Contains(news, text) {
			t.Errorf("missing %q in Security incidents", text)
		}
	}
	if strings.Contains(news, "Advisory") || strings.Contains(news, "CVE-") {
		t.Error("unexpected vulnerability label in Security incidents")
	}
}

func TestBriefingScrollLists(t *testing.T) {
	s := testServer(t)
	s.feeds = newFeedCache()
	for i := range sources {
		s.feeds.next[i] = time.Now().Add(time.Hour)
	}
	for i := range maxHeadlines {
		s.feeds.views[0].Items = append(s.feeds.views[0].Items, briefItem{Title: fmt.Sprintf("Update %02d", i)})
		s.feeds.news = append(s.feeds.news, briefItem{Title: fmt.Sprintf("Incident %02d", i), Publisher: "News"})
	}

	page := request(s, "GET", "/screen/1/").Body.String()
	high, news, _ := strings.Cut(page, `<section class="news"`)
	for label, column := range map[string]string{"Update": high, "Incident": news} {
		rows := strings.Split(column, "<li>")
		if !strings.Contains(column, `class="viewport"`) || len(rows)-1 != maxHeadlines {
			t.Fatalf("%s column should render all %d rows without hiding any", label, maxHeadlines)
		}
		for i, row := range rows[1:] {
			title := fmt.Sprintf("%s %02d", label, i)
			if !strings.Contains(row, title) || strings.Count(column, title) != 1 {
				t.Errorf("expected %q exactly once in row %d", title, i+1)
			}
		}
	}
}

func TestBriefingDelivery(t *testing.T) {
	s := testServer(t)
	s.feeds = newFeedCache()
	for i := range sources {
		s.feeds.next[i] = time.Now().Add(time.Hour)
	}
	s.feeds.views[0] = feedState{Items: []briefItem{{Title: "<script>test</script>", ID: "CVE-2025-1234", Severity: "HIGH", Score: "8.0"}}, Failed: true, Updated: time.Now()}
	w := request(s, "GET", "/screen1")
	page := w.Body.String()
	if strings.Contains(page, "<script>test") || !strings.Contains(page, "&lt;script&gt;test") || !strings.Contains(page, "data-stale") || !strings.Contains(page, "CVE-2025-1234") {
		t.Fatal("expected an escaped cached headline")
	}
	r := httptest.NewRequest("GET", "/screen/1/", nil)
	r.Header.Set("If-None-Match", w.Header().Get("ETag"))
	response := httptest.NewRecorder()
	s.ServeHTTP(response, r)
	if response.Code != http.StatusNotModified || response.Body.Len() != 0 {
		t.Error("unchanged feed should return 304")
	}
	for _, asset := range []string{"briefing.css", "briefing.js"} {
		if w := request(s, "GET", "/screen/"+asset); w.Code != 200 || w.Body.Len() == 0 {
			t.Errorf("missing %s", asset)
		}
	}
}
