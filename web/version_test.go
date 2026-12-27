package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestScreenAssetVersions(t *testing.T) {
	s := testServer(t)
	validVersion := regexp.MustCompile(`^[a-f0-9]{64}$`)
	for _, screen := range []struct {
		path, version string
		files         []string
	}{
		{"1", briefVersion, []string{"briefing.html", "briefing.js", "briefing.css"}},
		{"2", screenVersion, []string{"screen.html", "screen.css", "briefing.js"}},
	} {
		if !validVersion.MatchString(screen.version) {
			t.Fatalf("invalid version %q", screen.version)
		}
		for _, path := range []string{"/screen" + screen.path, "/screen/" + screen.path + "/"} {
			if body := request(s, "GET", path).Body.String(); !strings.Contains(body, `data-version="`+screen.version+`"`) {
				t.Errorf("missing asset version at %s", path)
			}
		}
		assets := fstest.MapFS{}
		for _, name := range screen.files {
			data, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			assets[name] = &fstest.MapFile{Data: data}
		}
		if assetVersion(assets) != screen.version {
			t.Fatalf("screen %s version should cover exactly %v", screen.path, screen.files)
		}
		for name, file := range assets {
			assets[name] = &fstest.MapFile{Data: []byte("updated")}
			if assetVersion(assets) == screen.version {
				t.Errorf("editing %s must change the version", name)
			}
			assets[name] = file
		}
	}
}

func TestBriefingVersionIgnoresHeadlines(t *testing.T) {
	s := testServer(t)
	s.feeds = newFeedCache()
	for i := range sources {
		s.feeds.next[i] = time.Now().Add(time.Hour)
	}
	s.feeds.client.Transport = feedTransport(briefingRSS)
	cves := request(s, "GET", "/screen1")
	news := request(s, "GET", "/screen2")
	s.feeds.refresh(0)
	updated := request(s, "GET", "/screen1")
	if cves.Header().Get("ETag") == updated.Header().Get("ETag") ||
		!strings.Contains(updated.Body.String(), `data-version="`+briefVersion+`"`) {
		t.Fatal("new CVEs should change the ETag but keep the same asset version")
	}
	if news.Header().Get("ETag") != request(s, "GET", "/screen2").Header().Get("ETag") {
		t.Fatal("new CVEs should not change the news edition")
	}
	s.feeds.refresh(1)
	updatedNews := request(s, "GET", "/screen2")
	if news.Header().Get("ETag") == updatedNews.Header().Get("ETag") ||
		!strings.Contains(updatedNews.Body.String(), `data-version="`+screenVersion+`"`) {
		t.Fatal("new headlines should change the ETag but keep the same asset version")
	}
	if updated.Header().Get("ETag") != request(s, "GET", "/screen1").Header().Get("ETag") {
		t.Fatal("new headlines should not change the CVE edition")
	}
}
