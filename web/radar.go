package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	radarAPI    = "https://opendataapi.dmi.dk/v1/radardata/"
	radarIndex  = radarAPI + "collections/volume/items?scanType=fullRange&sortorder=datetime,DESC&limit=5"
	radarMaxAge = 30 * time.Minute
)

// DMI Open Data station IDs and the corresponding ODIM node identifiers.
var radarNodes = map[string]string{
	"60960": "dkrom", // Rømø
	"06036": "dksin", // Sindal
	"06133": "dksam", // Samsø
	"06177": "dkste", // Stevns
	"06194": "dkbor", // Bornholm
}

type radarImage struct {
	observed time.Time
	picture  []byte
	etag     string
	stations int
	cached   bool
}

type radarCache struct {
	mu        sync.Mutex
	transport http.RoundTripper
	next      time.Time
	image     radarImage
	sweeps    map[string]*radarSweep
}

func (c *radarCache) serve(w http.ResponseWriter, r *http.Request) {
	img := c.lookup()
	if img.picture == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	if img.cached {
		w.Header().Set("X-Radar-Cached", "true")
	}
	if img.stations < len(radarNodes) {
		w.Header().Set("X-Radar-Partial", "true")
	}
	// A late station may complete a frame without changing its observation time.
	w.Header().Set("ETag", img.etag)
	http.ServeContent(w, r, "radar.png", img.observed, bytes.NewReader(img.picture))
}

func (c *radarCache) lookup() radarImage {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if !now.Before(c.next) {
		c.refresh(now)
	}
	if time.Since(c.image.observed) > radarMaxAge {
		return radarImage{}
	}
	return c.image
}

func (c *radarCache) refresh(now time.Time) {
	c.next = now.Add(time.Minute)
	client := &http.Client{
		Transport: c.transport,
		Timeout:   8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	cycle := latestRadar(radarGet(client, radarIndex, 64<<10), now)
	if cycle.observed.IsZero() || cycle.observed.Before(c.image.observed) {
		c.image.cached = true
		return
	}

	// Never mix observation times. On a partial refresh retry only the
	// missing stations, keeping each successful low sweep in memory.
	sweeps := c.sweeps
	if cycle.observed.After(c.image.observed) {
		sweeps = make(map[string]*radarSweep)
	}
	before := len(sweeps)
	type volume struct {
		node string
		data []byte
	}
	downloads := make(chan volume)
	pending := 0
	for node, name := range cycle.files {
		if sweeps[node] == nil {
			pending++
			go func() {
				downloads <- volume{node, radarGet(client, radarAPI+"download/"+name, 16<<20)}
			}()
		}
	}
	// Download in parallel but decode one at a time, so only one seekable
	// file needs to fit on the container's temporary filesystem.
	for range pending {
		v := <-downloads
		if sweep := readRadarSweep(v.data, v.node, cycle.observed); sweep != nil {
			sweeps[v.node] = sweep
		}
	}
	if len(sweeps) == 0 {
		c.image.cached = true
		return
	}
	if len(sweeps) > before {
		picture := projectRadar(sweeps)
		c.sweeps = sweeps
		c.image = radarImage{
			observed: cycle.observed, picture: picture, stations: len(sweeps),
			etag: fmt.Sprintf(`"%d-%x"`, cycle.observed.Unix(), sha256.Sum256(picture)),
		}
	}
	c.image.cached = false
	if due := cycle.created.Add(10 * time.Minute); len(sweeps) == len(radarNodes) && due.After(c.next) {
		c.next = due
	}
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
	if res.StatusCode != http.StatusOK || res.ContentLength > limit {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil
	}
	return data
}

type radarCycle struct {
	observed, created time.Time
	files             map[string]string
}

// The five latest full-range volumes may straddle a publication boundary.
// Only use names derived from known stations and the newest scan time.
func latestRadar(data []byte, now time.Time) radarCycle {
	var index struct {
		Features []struct {
			ID, Collection string
			Properties     struct {
				ScanType, StationID string
				Datetime, Created   time.Time
			}
		}
	}
	if json.Unmarshal(data, &index) != nil {
		return radarCycle{}
	}
	var cycle radarCycle
	for _, item := range index.Features {
		p := item.Properties
		node := radarNodes[p.StationID]
		at := p.Datetime.UTC()
		name := node + "_" + at.Format("200601021504") + ".vol.h5"
		if node == "" || item.Collection != "volume" || p.ScanType != "fullRange" ||
			item.ID != name || at.After(now) || now.Sub(at) > radarMaxAge ||
			p.Created.After(now) || at.Before(cycle.observed) {
			continue
		}
		if at.After(cycle.observed) {
			cycle = radarCycle{observed: at, files: make(map[string]string)}
		}
		cycle.files[node] = name
		if p.Created.After(cycle.created) {
			cycle.created = p.Created
		}
	}
	return cycle
}
