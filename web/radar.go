package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	radarIndex  = "https://tiles.yr.no/api/precipitation-observations/available.json"
	radarMaxAge = 20 * time.Minute
)

// Accept only Yr's observation tiles, never an arbitrary URL from the index.
var radarTemplate = regexp.MustCompile(`^https://tiles\.yr\.no/(api|met)/precipitation-observations/[a-zA-Z0-9-]+/([0-9]{12})/tiles/\{z\}/\{x\}/\{y\}\.png$`)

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

// Check the index at most once a minute across all kiosks. Only replace
// the previous picture once all eight tiles of a newer scan are ready.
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
		frame, template := latestRadar(radarGet(client, radarIndex), now)
		c.cached = frame.Before(c.observed)
		if frame.After(c.observed) {
			picture := radarPicture(client, template)
			c.cached = picture == nil
			if picture != nil {
				c.picture, c.observed = picture, frame
			}
		}
	}
	if time.Since(c.observed) > radarMaxAge {
		return nil, time.Time{}, false
	}
	return c.picture, c.observed, c.cached
}

func radarGet(client *http.Client, url string) []byte {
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
	const limit = 512 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit {
		return nil
	}
	return data
}

func latestRadar(data []byte, now time.Time) (time.Time, string) {
	var index struct {
		Scheme string
		Times  []struct {
			Time  string
			Tiles struct{ PNG string }
		}
	}
	if json.Unmarshal(data, &index) != nil || index.Scheme != "xyz" {
		return time.Time{}, ""
	}
	var latest time.Time
	var template string
	for _, frame := range index.Times {
		t, err := time.Parse(time.RFC3339, frame.Time)
		if err != nil || t.After(now) || now.Sub(t) > radarMaxAge || !t.After(latest) {
			continue
		}
		if match := radarTemplate.FindStringSubmatch(frame.Tiles.PNG); match != nil && match[2] == t.UTC().Format("200601021504") {
			latest, template = t, frame.Tiles.PNG
		}
	}
	return latest, template
}

func radarPicture(client *http.Client, template string) []byte {
	// Zoom 6, columns 32–35 and rows 19–20. See drawMap in screen.js.
	const tile = 256
	var tiles [8]image.Image
	var wg sync.WaitGroup
	for i := range tiles {
		wg.Go(func() {
			path := fmt.Sprintf("6/%d/%d", 32+i%4, 19+i/4)
			url := strings.Replace(template, "{z}/{x}/{y}", path, 1)
			data := radarGet(client, url)
			cfg, err := png.DecodeConfig(bytes.NewReader(data))
			if err != nil || cfg.Width != tile || cfg.Height != tile {
				return
			}
			if img, err := png.Decode(bytes.NewReader(data)); err == nil {
				tiles[i] = img
			}
		})
	}
	wg.Wait()
	img := image.NewNRGBA(image.Rect(0, 0, 4*tile, 2*tile))
	for i, src := range tiles {
		if src == nil {
			return nil
		}
		at := image.Pt(i%4*tile, i/4*tile)
		draw.Draw(img, src.Bounds().Add(at), src, image.Point{}, draw.Src)
	}
	// Yr uses black for dry weather and white for missing coverage.
	// Keep the six precipitation colors and hatch areas without a reading.
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			p := img.NRGBAAt(x, y)
			if p.R == p.G && p.G == p.B {
				p.A = 0
				if p.R == 255 && (x+y)%8 == 0 {
					p.R, p.G, p.B, p.A = 18, 30, 45, 80
				}
				img.SetNRGBA(x, y, p)
			}
		}
	}
	var buf bytes.Buffer
	if png.Encode(&buf, img) != nil {
		return nil
	}
	return buf.Bytes()
}
