package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const radarTestPath = "/screen/radar.png"

func radarTestIndex(at time.Time) string {
	return fmt.Sprintf(`{"features":[{"id":"dk.com.%s.500_max.h5","collection":"composite",
		"properties":{"datetime":%q,"created":%q,"scanType":"fullRange"}}]}`,
		at.Format("200601021504"), at.Format(time.RFC3339), at.Add(10*time.Minute).Format(time.RFC3339))
}

func TestRadarEndpoint(t *testing.T) {
	// Synthetic, compressed ODIM HDF5 with three 21x21 patches on a dry
	// grid. Update its fixed-length date and time fields to a recent scan.
	scan, err := os.ReadFile("testdata/dmi-composite.h5")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(10 * time.Minute).Add(-10 * time.Minute)
	body := strings.Replace(string(scan), "20260101", at.Format("20060102"), 1)
	body = strings.Replace(body, "120001", at.Format("1504")+"01", 1)
	index := radarTestIndex(at)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	s := testServer(t)
	var calls atomic.Int32
	s.radar.transport = feedTransport(func(r *http.Request) (int, string) {
		calls.Add(1)
		if r.Method != "GET" || !strings.Contains(r.UserAgent(), "Signage") {
			t.Errorf("unexpected radar request: %s %s %q", r.Method, r.URL, r.UserAgent())
		}
		switch r.URL.String() {
		case "https://opendataapi.dmi.dk/v1/radardata/collections/composite/items?scanType=fullRange&sortorder=datetime,DESC&limit=1":
			return 200, index
		case "https://opendataapi.dmi.dk/v1/radardata/download/dk.com." + at.Format("200601021504") + ".500_max.h5":
			return 200, body
		default:
			t.Errorf("unexpected radar URL %s", r.URL)
			return 404, ""
		}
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
			w.Header().Get("Last-Modified") != at.Format(http.TimeFormat) || data != nil && !bytes.Equal(data, w.Body.Bytes()) {
			t.Fatalf("unexpected radar response: %d %v", w.Code, w.Header())
		}
		data = w.Body.Bytes()
	}
	if calls.Load() != 2 {
		t.Fatalf("expected one index and one composite request, got %d", calls.Load())
	}
	frame, err := png.Decode(bytes.NewReader(data))
	if err != nil || frame.Bounds() != image.Rect(0, 0, 3072, 1536) {
		t.Fatalf("invalid radar image: %v", err)
	}
	// Web Mercator pixel centres for the fixture's known geographic locations.
	for _, p := range []struct {
		name string
		x, y int
		want color.NRGBA
	}{
		{"Esbjerg, 35 dBZ", 1152, 844, color.NRGBA{0, 85, 255, 255}},
		{"Aarhus, 20 dBZ", 1395, 677, color.NRGBA{0, 170, 255, 255}},
		{"Odense, dry", 1419, 858, color.NRGBA{}},
	} {
		if got := color.NRGBAModel.Convert(frame.At(p.x, p.y)); got != p.want {
			t.Errorf("%s color = %v, want %v", p.name, got, p.want)
		}
	}
	// Copenhagen has no measurements in this fixture.
	var hatched int
	for y := 781; y < 797; y++ {
		for x := 1712; x < 1728; x++ {
			if _, _, _, a := frame.At(x, y).RGBA(); a != 0 {
				hatched++
			}
		}
	}
	if hatched == 0 || hatched == 16*16 {
		t.Error("areas without radar coverage should be hatched")
	}

	s.radar.next = time.Time{}
	req := httptest.NewRequest("GET", radarTestPath, nil)
	req.Header.Set("If-Modified-Since", at.Format(http.TimeFormat))
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != 304 || w.Body.Len() != 0 || calls.Load() != 3 {
		t.Fatal("unchanged index should reuse the processed composite and return 304")
	}
	index = `{"features":[]}`
	s.radar.next = time.Time{}
	if w := request(s, "GET", radarTestPath); w.Header().Get("X-Radar-Cached") != "true" || !bytes.Equal(data, w.Body.Bytes()) {
		t.Fatal("empty index did not preserve the last recent frame")
	}
	s.radar.observed = at.Add(-31 * time.Minute)
	if w := request(s, "GET", radarTestPath); w.Code != http.StatusServiceUnavailable || w.Body.Len() != 0 {
		t.Fatal("served an expired scan during a radar outage")
	}
	if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
		t.Fatalf("unexpected temporary files: %v (%v)", entries, err)
	}
}

func TestInvalidRadarIndex(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 22, 0, 0, time.UTC)
	at := now.Add(-22 * time.Minute)
	valid := radarTestIndex(at)
	if frame, _ := latestRadar([]byte(valid), now); !frame.Equal(at) {
		t.Fatal("expected full-range scan to remain valid between publications")
	}
	for name, frame := range map[string]string{
		"stale":    radarTestIndex(at.Add(-31 * time.Minute)),
		"future":   radarTestIndex(at.Add(time.Hour)),
		"doppler":  strings.Replace(valid, "fullRange", "doppler", 1),
		"external": strings.Replace(valid, "dk.com.", "https://example.org/", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if got, _ := latestRadar([]byte(frame), now); !got.IsZero() {
				t.Errorf("accepted invalid index for %v", got)
			}
		})
	}
}

func TestInvalidRadarComposite(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	body, err := os.ReadFile("testdata/dmi-composite.h5")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for name, invalid := range map[string][]byte{
		"truncated":  body[:256],
		"projection": bytes.Replace(body, []byte("+lat_0=56"), []byte("+lat_0=55"), 1),
		"wrong time": bytes.Replace(body, []byte("120001"), []byte("121001"), 1),
	} {
		if radarPicture(invalid, at) != nil {
			t.Errorf("accepted invalid composite: %s", name)
		}
	}
	if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
		t.Fatalf("unexpected temporary files: %v (%v)", entries, err)
	}
}

func TestRadarProjection(t *testing.T) {
	// DMI grid corners from the composite metadata, plus PROJ reference points.
	for _, p := range []struct{ lat, lon, col, row float64 }{
		{60, 3, 0, 0},
		{59.8277084278011, 20.7351401748928, 1983, 0},
		{52.2942720643281, 4.37908270052559, 0, 1727},
		{52.1591612050592, 18.8932808703981, 1983, 1727},
		{55.4606, 8.4431, 575.6027004, 1054.7659375},
		{55.0677, 14.7494, 1378.4406970, 1130.3037474},
	} {
		x, y := radarMeters(radarLatitude(p.lat), radarLongitude(p.lon))
		col, row := (x-dmiWest)/500, (dmiNorth-y)/500
		if math.Abs(col-p.col) > .00001 || math.Abs(row-p.row) > .00001 {
			t.Errorf("(%f,%f) maps to (%f,%f), want (%f,%f)", p.lat, p.lon, col, row, p.col, p.row)
		}
	}
}

func TestRadarLevels(t *testing.T) {
	levels := radarLevels(.5, -32, 200, 1.6)
	for i, code := range []int{62, 69, 88, 111, 133, 148} {
		if levels[code-1] != byte(i) || levels[code] != byte(i+1) {
			t.Errorf("unexpected rain level boundary at code %d", code)
		}
	}
	if levels[0] != 0 || levels[255] != 0 {
		t.Error("undetect and missing data must not be colored as precipitation")
	}
}
