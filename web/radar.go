package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	radarAPI    = "https://opendataapi.dmi.dk/v1/radardata/"
	radarIndex  = radarAPI + "collections/composite/items?scanType=fullRange&sortorder=datetime,DESC&limit=1"
	radarMaxAge = 30 * time.Minute
)

type radarCache struct {
	mu        sync.Mutex
	transport http.RoundTripper
	next      time.Time
	observed  time.Time
	picture   []byte
	cached    bool
}

func (c *radarCache) serve(w http.ResponseWriter, r *http.Request) {
	data, observed, cached := c.lookup()
	if data == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	if cached {
		w.Header().Set("X-Radar-Cached", "true")
	}
	http.ServeContent(w, r, "radar.png", observed, bytes.NewReader(data))
}

// DMI alternates full-range and shorter Doppler scans. The full-range
// composite is published every ten minutes, some time after the observation.
func (c *radarCache) lookup() ([]byte, time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if !now.Before(c.next) {
		c.next = now.Add(time.Minute)
		client := &http.Client{
			Transport: c.transport,
			Timeout:   4 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		frame, created := latestRadar(radarGet(client, radarIndex, 64<<10), now)
		c.cached = frame.Before(c.observed)
		if frame.After(c.observed) {
			data := radarGet(client, radarAPI+"download/"+radarFilename(frame), 4<<20)
			picture := radarPicture(data, frame)
			c.cached = picture == nil
			if picture != nil {
				c.picture, c.observed = picture, frame
			}
		}
		// Share the image until the next publication is due. Retry a
		// failed or delayed download on the next one-minute kiosk check.
		if due := created.Add(10 * time.Minute); !c.cached && due.After(c.next) {
			c.next = due
		}
	}
	if time.Since(c.observed) > radarMaxAge {
		return nil, time.Time{}, false
	}
	return c.picture, c.observed, c.cached
}

func radarGet(client *http.Client, url string, limit int64) []byte {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", "Signage/1.0 (https://github.com/define42/Signage)")
	res, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil
	}
	return data
}

// Construct the download path from the observation time. Never follow a
// URL supplied by the index.
func radarFilename(t time.Time) string {
	return "dk.com." + t.UTC().Format("200601021504") + ".500_max.h5"
}

func latestRadar(data []byte, now time.Time) (time.Time, time.Time) {
	var index struct {
		Features []struct {
			ID, Collection string
			Properties     struct {
				ScanType          string
				Datetime, Created time.Time
			}
		}
	}
	if json.Unmarshal(data, &index) != nil || len(index.Features) != 1 {
		return time.Time{}, time.Time{}
	}
	item := index.Features[0]
	p := item.Properties
	if item.Collection != "composite" || p.ScanType != "fullRange" ||
		item.ID != radarFilename(p.Datetime) || p.Datetime.After(now) ||
		now.Sub(p.Datetime) > radarMaxAge || p.Created.After(now) {
		return time.Time{}, time.Time{}
	}
	return p.Datetime.UTC(), p.Created
}
