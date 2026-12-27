package main

import (
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	incident = regexp.MustCompile(`(?i)\b(?:breach\w*|leak\w*|hack\w*|(?:cyber)?attack\w*|ransomware|malware|phish\w*|backdoor\w*|` +
		`botnet\w*|spyware|infostealer\w*|skimm\w*|fraud|scam\w*|extortion|theft|stolen|steal\w*|compromis\w*|hijack\w*|` +
		`exploit\w*|intrusion\w*|outage\w*|disruption\w*|incident\w*|unauthorized access|malicious|exposes?|infect\w*|ddos|passwords|credentials)\b`)
	promoLabel = regexp.MustCompile(`(?i)\b(?:sponsored|ads?|advertisement|advertorial|deals?|promotions?|promoted|webinars?|partner content)\b`)
	promoText  = regexp.MustCompile(`(?i)(?:^|[\[(|:]\s*)(?:sponsored|ad|advertisement|advertorial|promotion|promoted|partner content|deals?)\b|` +
		`\b(?:sponsored (?:by|post|content)|register (?:now|today)|webinar|free trial|limited[ -]time offer|buy now)\b|[0-9]+% off\b`)
	promoLink = regexp.MustCompile(`(?i)/(?:deals?|sponsored|webinars?|promotions?|partner-content)/`)
	words     = regexp.MustCompile(`[\pL\pN]+`)
)

// Both publishers also carry promotions, opinion and product announcements.
func isIncident(title, description, link, labels string) bool {
	return incident.MatchString(title) && !promoLabel.MatchString(labels) &&
		!promoLink.MatchString(link) && !promoText.MatchString(title) && !promoText.MatchString(description)
}

func articleKey(link string) string {
	u, err := url.Parse(link)
	if err != nil || u.Host == "" {
		return ""
	}
	q := u.Query()
	for key := range q {
		if strings.HasPrefix(strings.ToLower(key), "utm_") || key == "fbclid" || key == "gclid" {
			q.Del(key)
		}
	}
	u.RawQuery, u.Fragment = q.Encode(), ""
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimSuffix(u.Path, "/")
	return u.String()
}

type storyKey struct {
	title, link string
	terms       map[string]bool // true if the word occurs in the headline
}

func identify(item briefItem) storyKey {
	headline := words.FindAllString(strings.ToLower(item.Title), -1)
	key := storyKey{strings.Join(headline, " "), articleKey(item.URL), make(map[string]bool)}
	for _, term := range words.FindAllString(strings.ToLower(item.summary), 60) {
		if len(term) >= 5 {
			key.terms[term] = false
		}
	}
	for _, term := range headline {
		if len(term) >= 5 {
			key.terms[term] = true
		}
	}
	return key
}

// Different publishers often describe the same incident with different titles.
// Match exact links/headlines first. For rewrites, require recent reports with
// both a shared headline term and substantial overlap in the opening text.
func (a storyKey) overlaps(b storyKey) bool {
	common := 0
	sharedHeadlineTerm := false
	for term, inTitle := range a.terms {
		if otherTitle, found := b.terms[term]; found {
			common++
			sharedHeadlineTerm = sharedHeadlineTerm || (inTitle && otherTitle)
		}
	}
	return sharedHeadlineTerm && common >= 6 && common*4 >= min(len(a.terms), len(b.terms))
}

func mergeIncidents(left, right []briefItem) []briefItem {
	items := append(append([]briefItem(nil), left...), right...)
	sort.SliceStable(items, func(i, j int) bool { return items[i].Published.After(items[j].Published) })
	var result []briefItem
	var keys []storyKey
next:
	for _, item := range items {
		key := identify(item)
		for i, seen := range keys {
			if key.title == seen.title || key.link != "" && key.link == seen.link {
				continue next
			}
			if item.Publisher != result[i].Publisher && !item.Published.IsZero() &&
				result[i].Published.Sub(item.Published) <= 48*time.Hour && key.overlaps(seen) {
				continue next
			}
		}
		result = append(result, item)
		keys = append(keys, key)
		if len(result) == maxHeadlines {
			break
		}
	}
	return result
}
