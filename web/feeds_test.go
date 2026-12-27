package main

import (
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
<description>&lt;strong&gt;Severity :&lt;/strong&gt; 9.1 | CRITICAL&lt;br /&gt;</description>
<pubDate>Sat, 08 Mar 2025 13:15:00 +0100</pubDate>
</item><item><title><![CDATA[Second &amp; final]]></title><link>javascript:void(0)</link></item></channel></rss>`

func TestParseRSS(t *testing.T) {
	items, err := parseRSS(strings.NewReader(testRSS))
	if err != nil || len(items) != 2 {
		t.Fatalf("got %v, %v", items, err)
	}
	if items[0] != (briefItem{ID: "CVE-2025-1234", Title: "Product security update", Score: "9.1", Severity: "CRITICAL",
		URL: "https://cvefeed.io/example", Published: time.Date(2025, 3, 8, 12, 15, 0, 0, time.UTC)}) {
		t.Errorf("unexpected CVE: %+v", items[0])
	}
	if items[1].Title != "Second & final" || items[1].URL != "" || items[1].Score != "" {
		t.Errorf("unexpected news: %+v", items[1])
	}
	rdf := `<rdf:RDF xmlns:rdf="urn:rdf" xmlns:dc="urn:dc"><item><title>CVE-2025-4567</title>
		<description>Example bulletin</description><dc:date>2025-01-02T03:04:05Z</dc:date></item></rdf:RDF>`
	items, err = parseRSS(strings.NewReader(rdf))
	if err != nil || len(items) != 1 || items[0].Title != "Example bulletin" || items[0].Published.Hour() != 3 {
		t.Fatalf("RDF: %+v, %v", items, err)
	}
	for _, bad := range []string{"<html>Unavailable</html>", "<rss><channel/></rss>", "<rss><item>"} {
		if _, err := parseRSS(strings.NewReader(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

type feedTransport func(*http.Request) (int, string)

func (f feedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	code, body := f(req)
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: req}, nil
}

func TestFeedRequests(t *testing.T) {
	want := []string{
		"https://cvefeed.io/rssfeed/severity/high.xml",
		"https://www.nsa.gov/DesktopModules/ArticleCS/RSS.ashx?ContentType=1&Site=1282&max=20",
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
		return 200, testRSS
	})
	now := time.Now()
	// Repeated requests from multiple kiosks must not trigger extra downloads.
	for i := 0; i < 10; i++ {
		c.snapshot(now)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		loaded := 0
		for _, v := range c.snapshot(now) {
			if len(v.Items) == 2 {
				loaded++
			}
		}
		if loaded == len(sources) {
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
	if !stale.Failed || stale.Updated != first.Updated || stale.Items[0] != first.Items[0] {
		t.Errorf("lost cached entry: %+v", stale)
	}
	offline.Store(false)
	c.refresh(0)
	if c.snapshot(now)[0].Failed {
		t.Error("not recovered")
	}
}

func TestBriefingColumns(t *testing.T) {
	s := testServer(t)
	s.feeds = newFeedCache()
	for i := range sources {
		s.feeds.next[i] = time.Now().Add(time.Hour)
	}
	s.feeds.views[0].Items = []briefItem{{ID: "CVE-2026-1234", Title: "Product update"}}
	s.feeds.views[1].Items = []briefItem{{Title: "Agency announcement", Published: time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)}}

	page := request(s, "GET", "/screen/1/").Body.String()
	high, news, ok := strings.Cut(page, `<section class="nsa"`)
	if !ok || !strings.Contains(high, `<section class="high"`) || !strings.Contains(high, "Product update") || !strings.Contains(news, "Agency announcement") {
		t.Fatal("expected High & critical followed by NSA News with separate headlines")
	}
	if !strings.Contains(high, `<ol data-size="8"`) || !strings.Contains(news, `<ol data-size="8"`) {
		t.Error("both columns should show up to eight items per page")
	}
	if !strings.Contains(news, "10 Sep 2026") || strings.Contains(news, "Advisory") || strings.Contains(news, "CVE-") {
		t.Error("expected a full NSA publication date without a vulnerability label")
	}
}

func TestBriefingDelivery(t *testing.T) {
	s := testServer(t)
	s.feeds = newFeedCache()
	for i := range sources {
		s.feeds.next[i] = time.Now().Add(time.Hour)
	}
	s.feeds.views[0] = feedView{Items: []briefItem{{Title: "<script>test</script>", ID: "CVE-2025-1234", Severity: "HIGH", Score: "8.0"}}, Failed: true, Updated: time.Now()}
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
