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
	Description                     string
	Published                       time.Time
}

const (
	cveFeedURL   = "https://cvefeed.io/rssfeed/severity/high.xml"
	maxHeadlines = 24
)

var (
	markup           = regexp.MustCompile(`<[^>]+>`)
	bulletinID       = regexp.MustCompile(`^CVE-[0-9]{4}-[0-9]{4,}\b`)
	descriptionLabel = regexp.MustCompile(`(?i)\bDescription\s*:`)
	descriptionEnd   = regexp.MustCompile(`(?i)\b(?:Severity\s*:|Visit the link for more details\b)`)
	severityPattern  = regexp.MustCompile(`(?i)Severity\s*:\s*(10(?:\.0)?|[0-9](?:\.[0-9])?)\s*\|\s*(LOW|MEDIUM|HIGH|CRITICAL)\b`)
)

func plainText(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(markup.ReplaceAllString(s, " "))), " ")
}

// CVE Feed wraps the description in a block of labelled metadata. Other RSS
// entries can contain just the description, with no labels.
func cveDescription(text, title string) string {
	if label := descriptionLabel.FindStringIndex(text); label != nil {
		text = text[label[1]:]
	} else if strings.HasPrefix(text, "CVE ID") || strings.HasPrefix(text, "Published :") {
		return ""
	}
	if end := descriptionEnd.FindStringIndex(text); end != nil {
		text = text[:end[0]]
	}
	text = strings.TrimSpace(text)
	if text == title {
		return ""
	}
	// Some publishers repeat the entire headline before the details.
	return strings.TrimPrefix(text, title+" - ")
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
		item := briefItem{Published: publication(raw.PubDate)}
		if item.Published.IsZero() {
			item.Published = publication(raw.Date)
		}
		item.ID = bulletinID.FindString(title)
		item.Title = strings.TrimLeft(strings.TrimPrefix(title, item.ID), " -:–—")
		if match := severityPattern.FindStringSubmatch(desc); match != nil {
			item.Score, item.Severity = match[1], strings.ToUpper(match[2])
		}
		item.Description = cveDescription(desc, item.Title)
		if item.Title == "" {
			item.Title, item.Description = item.Description, ""
		}
		if item.Title == "" {
			continue
		}
		if u, err := url.Parse(strings.TrimSpace(raw.Link)); err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil {
			item.URL = u.String()
		}
		result = append(result, item)
	}
	if len(result) == 0 {
		return nil, errors.New("no usable RSS items")
	}
	return result, nil
}

type feedView struct {
	Items          []briefItem
	Updated        time.Time
	Critical, High int
	Failed         bool
}

func (v feedView) Loading() bool {
	return v.Updated.IsZero() && !v.Failed
}

type feedCache struct {
	client *http.Client
	mu     sync.Mutex
	view   feedView
	next   time.Time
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

// Only Screen 1 triggers a refresh. All kiosks share the last good edition
// while the next one downloads.
func (c *feedCache) snapshot(now time.Time) feedView {
	if c == nil {
		return feedView{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !now.Before(c.next) {
		c.next = now.Add(10 * time.Minute)
		go c.refresh()
	}
	return c.view
}

// Pick the newest distinct CVEs before grouping them, so an older critical
// entry cannot displace a more recent high one.
func latestCVEs(items []briefItem) []briefItem {
	sort.SliceStable(items, func(i, j int) bool { return items[i].Published.After(items[j].Published) })
	seen := make(map[string]bool)
	var selected []briefItem
	for _, item := range items {
		if item.ID == "" || seen[item.ID] || (item.Severity != "CRITICAL" && item.Severity != "HIGH") {
			continue
		}
		seen[item.ID] = true
		selected = append(selected, item)
		if len(selected) == maxHeadlines {
			break
		}
	}
	sort.SliceStable(selected, func(i, j int) bool {
		return selected[i].Severity == "CRITICAL" && selected[j].Severity == "HIGH"
	})
	return selected
}

func (c *feedCache) refresh() {
	items, err := c.fetch()
	if err == nil {
		items = latestCVEs(items)
		if len(items) == 0 {
			err = errors.New("no usable high or critical CVEs")
		}
	}
	if err != nil {
		log.Printf("CVE Feed unavailable: %v", err)
		c.mu.Lock()
		c.view.Failed = true
		c.mu.Unlock()
		return
	}
	view := feedView{Items: items, Updated: time.Now().UTC()}
	for _, item := range items {
		switch item.Severity {
		case "CRITICAL":
			view.Critical++
		case "HIGH":
			view.High++
		}
	}
	c.mu.Lock()
	c.view = view
	c.mu.Unlock()
}

func (c *feedCache) fetch() ([]briefItem, error) {
	req, err := http.NewRequest(http.MethodGet, cveFeedURL, nil)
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
