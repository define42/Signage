package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	radarTestPath = "/screen/radar.png"
	yrTestBase    = "https://tiles.yr.no/api/precipitation-observations/"
	yrTestTiles   = yrTestBase + "01a2b857-8b5f-7fb6-838c-0d2bb9791792/"
)

func yrTestFrame(at time.Time) string {
	return fmt.Sprintf(`{"time":%q,"tiles":{"png":"%s%s/tiles/{z}/{x}/{y}.png"}}`,
		at.Format(time.RFC3339), yrTestTiles, at.Format("200601021504"))
}

func TestRadarEndpoint(t *testing.T) {
	now := time.Now().UTC().Truncate(5 * time.Minute)
	frames := strings.Join([]string{
		yrTestFrame(now.Add(-10 * time.Minute)), yrTestFrame(now), yrTestFrame(now.Add(-5 * time.Minute)),
	}, ",")
	prefix := yrTestTiles + now.Format("200601021504") + "/tiles/6/"
	colors := []color.NRGBA{{0x5e, 0xd7, 0xff, 255}, {0, 0x80, 0xff, 255}}
	tiles := make(map[string]string)
	for y := range 2 {
		for x := range 4 {
			tile := image.NewRGBA(image.Rect(0, 0, 256, 256))
			draw.Draw(tile, tile.Bounds(), image.Black, image.Point{}, draw.Src)
			draw.Draw(tile, image.Rect(0, 1, 16, 2), image.White, image.Point{}, draw.Src)
			// A unique local position in each tile detects swapped or repeated tiles.
			tile.Set(10+x, 20+y, colors[y])
			var b bytes.Buffer
			if err := png.Encode(&b, tile); err != nil {
				t.Fatal(err)
			}
			tiles[fmt.Sprintf("%s%d/%d.png", prefix, 32+x, 19+y)] = b.String()
		}
	}
	s := testServer(t)
	var calls atomic.Int32
	s.radar.transport = feedTransport(func(r *http.Request) (int, string) {
		calls.Add(1)
		if r.Method != "GET" || !strings.Contains(r.UserAgent(), "Signage") {
			t.Errorf("unexpected radar request: %s %s %q", r.Method, r.URL, r.UserAgent())
		}
		if r.URL.String() == yrTestBase+"available.json" {
			return 200, `{"scheme":"xyz","times":[` + frames + `]}`
		}
		if data, ok := tiles[r.URL.String()]; ok {
			if data == "" {
				return 503, ""
			}
			return 200, data
		}
		t.Errorf("unexpected tile URL %s", r.URL)
		return 404, ""
	})
	if w := request(s, "HEAD", radarTestPath); w.Code != 200 || w.Body.Len() != 0 || calls.Load() != 0 {
		t.Fatal("HEAD must not trigger radar lookups or return a body")
	}
	results := make(chan *httptest.ResponseRecorder, 4)
	for range cap(results) {
		go func() { results <- request(s, "GET", radarTestPath) }()
	}
	var data []byte
	for range cap(results) {
		w := <-results
		if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" ||
			w.Header().Get("Last-Modified") != now.Format(http.TimeFormat) || data != nil && !bytes.Equal(data, w.Body.Bytes()) {
			t.Fatalf("unexpected radar response: %d %v", w.Code, w.Header())
		}
		data = w.Body.Bytes()
	}
	if calls.Load() != 9 {
		t.Fatalf("expected one index and eight tile requests, got %d", calls.Load())
	}
	frame, err := png.Decode(bytes.NewReader(data))
	if err != nil || frame.Bounds() != image.Rect(0, 0, 1024, 512) {
		t.Fatalf("invalid radar image: %v", err)
	}
	if _, _, _, a := frame.At(0, 0).RGBA(); a != 0 {
		t.Error("dry area is opaque")
	}
	var hatched int
	for x := range 16 {
		if _, _, _, a := frame.At(x, 1).RGBA(); a != 0 {
			hatched++
		}
	}
	if hatched == 0 || hatched == 16 {
		t.Error("areas without radar coverage should be hatched")
	}
	for y := range 2 {
		for x := range 4 {
			if got := color.NRGBAModel.Convert(frame.At(256*x+10+x, 256*y+20+y)); got != colors[y] {
				t.Errorf("tile (%d,%d) rain color = %v, want %v", 32+x, 19+y, got, colors[y])
			}
		}
	}

	s.radar.next = time.Time{}
	if w := request(s, "GET", radarTestPath); w.Code != 200 || calls.Load() != 10 {
		t.Fatal("an unchanged index should reuse all eight tiles")
	}
	frames = ""
	s.radar.next = time.Time{}
	if w := request(s, "GET", radarTestPath); w.Header().Get("X-Radar-Cached") != "true" || !bytes.Equal(data, w.Body.Bytes()) {
		t.Fatal("empty index did not preserve the last recent frame")
	}
	s.radar.observed = now.Add(-21 * time.Minute)
	if w := request(s, "GET", radarTestPath); w.Code != http.StatusServiceUnavailable || w.Body.Len() != 0 {
		t.Fatal("served an expired scan during a radar outage")
	}

	tiles[prefix+"35/20.png"] = ""
	for name, frame := range map[string]string{
		"stale":    yrTestFrame(now.Add(-21 * time.Minute)),
		"external": strings.Replace(yrTestFrame(now), "tiles.yr.no", "tiles.yr.no.example.org", 1),
		"missing":  yrTestFrame(now),
	} {
		t.Run(name, func(t *testing.T) {
			frames = frame
			calls.Store(0)
			fresh := testServer(t)
			fresh.radar.transport = s.radar.transport
			if w := request(fresh, "GET", radarTestPath); w.Code != http.StatusServiceUnavailable {
				t.Errorf("expected 503, got %d", w.Code)
			}
			if name != "missing" && calls.Load() != 1 {
				t.Error("attempted to fetch an invalid frame")
			}
		})
	}
}
