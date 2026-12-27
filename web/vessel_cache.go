package main

import (
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const vesselURL = "https://ais.openwaters.io/v1/vessels?bbox=54.1,4.9,58.12,17.9&kind=vessel&max_age=5m"

type vesselCache struct {
	mu        sync.Mutex
	transport http.RoundTripper
	token     string
	next      time.Time
	updated   time.Time
	svg       []byte
}

func (c *vesselCache) serve(w http.ResponseWriter) {
	svg, updated := c.lookup()
	if svg == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Last-Modified", updated.UTC().Format(http.TimeFormat))
	w.Write(svg)
}

// Share one bounded request across kiosks. Only the rendered map is retained.
func (c *vesselCache) lookup() ([]byte, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if now.Before(c.next) {
		return c.svg, c.updated
	}
	c.next = now.Add(30 * time.Second)
	c.svg = nil
	req, err := http.NewRequest(http.MethodGet, vesselURL, nil)
	if err != nil {
		return nil, time.Time{}
	}
	req.Header.Set("User-Agent", "Signage/1.0 (https://github.com/define42/Signage)")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	client := http.Client{
		Transport: c.transport,
		Timeout:   5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, time.Time{}
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		value := res.Header.Get("Retry-After")
		until, _ := http.ParseTime(value)
		if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
			until = time.Now().Add(time.Duration(seconds) * time.Second)
		}
		if until.After(c.next) {
			c.next = until
		}
		return nil, time.Time{}
	}
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit {
		return nil, time.Time{}
	}
	c.svg = vesselOverlay(data, time.Now())
	c.updated = now
	return c.svg, c.updated
}
