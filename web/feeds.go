package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type briefItem struct {
	ID, Title, URL, Severity, Score string
	Published                       time.Time
}

type feedSource struct {
	Key, Heading, Publisher, URL string
}

var sources = [...]feedSource{
	{"high", "High & critical", "CVE Feed", "https://cvefeed.io/rssfeed/severity/high.xml"},
	{"nsa", "NSA News", "NSA", "https://www.nsa.gov/DesktopModules/ArticleCS/RSS.ashx?ContentType=1&Site=1282&max=20"},
}

var (
	markup          = regexp.MustCompile(`<[^>]+>`)
	bulletinID      = regexp.MustCompile(`^CVE-[0-9]{4}-[0-9]{4,}\b`)
	severityPattern = regexp.MustCompile(`(?i)Severity\s*:\s*(10(?:\.0)?|[0-9](?:\.[0-9])?)\s*\|\s*(LOW|MEDIUM|HIGH|CRITICAL)\b`)
)

func plainText(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(markup.ReplaceAllString(s, " "))), " ")
}

func publication(s string) time.Time {
	for _, layout := range []string{time.RFC1123Z, time.RFC1123, time.RFC3339, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST"} {
		if t, err := time.Parse(layout, strings.TrimSpace(s)); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// RSS 2.0 nests items inside channel. RSS 1.0 uses RDF siblings and dc:date.
func parseRSS(r io.Reader) ([]briefItem, error) {
	type entry struct {
		Title       string `xml:"title"`
		Link        string `xml:"link"`
		Description string `xml:"description"`
		PubDate     string `xml:"pubDate"`
		Date        string `xml:"date"`
	}
	var doc struct {
		Items []entry `xml:"channel>item"`
		RDF   []entry `xml:"item"`
	}
	if err := xml.NewDecoder(r).Decode(&doc); err != nil {
		return nil, err
	}
	var result []briefItem
	for _, raw := range append(doc.Items, doc.RDF...) {
		title := plainText(raw.Title)
		desc := plainText(raw.Description)
		item := briefItem{ID: bulletinID.FindString(title), Published: publication(raw.PubDate)}
		if item.Published.IsZero() {
			item.Published = publication(raw.Date)
		}
		item.Title = strings.TrimLeft(strings.TrimPrefix(title, item.ID), " -:–—")
		if item.Title == "" {
			item.Title = desc
		}
		if item.Title == "" {
			continue
		}
		if u, err := url.Parse(strings.TrimSpace(raw.Link)); err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil {
			item.URL = u.String()
		}
		if match := severityPattern.FindStringSubmatch(desc); match != nil {
			item.Score, item.Severity = match[1], strings.ToUpper(match[2])
		}
		result = append(result, item)
	}
	if len(result) == 0 {
		return nil, errors.New("no usable RSS items")
	}
	return result, nil
}

type feedView struct {
	feedSource
	Items   []briefItem
	Updated time.Time
	Failed  bool
}

type feedCache struct {
	client *http.Client
	mu     sync.Mutex
	views  [len(sources)]feedView
	next   [len(sources)]time.Time
}

func newFeedCache() *feedCache {
	return &feedCache{client: &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 3 || req.URL.Scheme != "https" || req.URL.Host != via[0].URL.Host {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}}
}

// Only active dashboards trigger work. A kiosk never waits for a publisher,
// and overlapping browser polls share the same in-flight fetch per source.
func (c *feedCache) snapshot(now time.Time) [len(sources)]feedView {
	var views [len(sources)]feedView
	if c != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		views = c.views
	}
	for i, source := range sources {
		views[i].feedSource = source
		if c != nil && !now.Before(c.next[i]) {
			c.next[i] = now.Add(10 * time.Minute)
			go c.refresh(i)
		}
	}
	return views
}

func (c *feedCache) refresh(i int) {
	source := sources[i]
	items, err := c.fetch(source.URL)
	if err != nil {
		log.Printf("Screen 1 %s unavailable: %v", source.Key, err)
	} else {
		sort.SliceStable(items, func(i, j int) bool { return items[i].Published.After(items[j].Published) })
		if len(items) > 24 {
			items = append([]briefItem(nil), items[:24]...)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.views[i].Failed = true // Retain the last good edition.
		return
	}
	c.views[i] = feedView{Items: items, Updated: time.Now().UTC()}
}

func (c *feedCache) fetch(address string) ([]briefItem, error) {
	req, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Signage/1.0 (+https://github.com/define42/Signage)")
	res, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	const maxBytes = 4 << 20
	limited := &io.LimitedReader{R: res.Body, N: maxBytes + 1}
	items, err := parseRSS(limited)
	if limited.N == 0 {
		return nil, errors.New("feed exceeds size limit")
	}
	return items, err
}
