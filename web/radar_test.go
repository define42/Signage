package main

import (
	"bytes"
	"encoding/binary"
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

func radarTestFeature(at time.Time, station, node string) string {
	return fmt.Sprintf(`{"id":"%s_%s.vol.h5","collection":"volume",
		"properties":{"datetime":%q,"created":%q,"scanType":"fullRange","stationId":%q}}`,
		node, at.Format("200601021504"), at.Format(time.RFC3339), at.Add(10*time.Minute).Format(time.RFC3339), station)
}

// The synthetic ODIM volume has constant sectors at 0.49°: north 35 dBZ,
// east 20 dBZ, south missing, west dry. The 15° sweep has 50 dBZ west.
func radarTestVolume(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/dmi-volume.h5")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func radarDouble(value float64) []byte {
	return binary.LittleEndian.AppendUint64(nil, math.Float64bits(value))
}

func TestRadarEndpoint(t *testing.T) {
	// Give each copy of the fixture its own station and a recent timestamp.
	data := radarTestVolume(t)
	at := time.Now().UTC().Truncate(10 * time.Minute).Add(-10 * time.Minute)
	data = bytes.ReplaceAll(data, []byte("20260101"), []byte(at.Format("20060102")))
	data = bytes.Replace(data, []byte("120000"), []byte(at.Format("150405")), 1)
	var features []string
	files := make(map[string]string)
	for _, station := range []struct {
		id, node string
		lat, lon float64
	}{
		{"60960", "dkrom", 55.173111, 8.552},
		{"06133", "dksam", 55.8119, 10.5853},
		{"06036", "dksin", 57.489306, 10.136472},
		{"06177", "dkste", 55.326194, 12.449278},
		{"06194", "dkbor", 55.11275, 14.887517},
	} {
		features = append(features, radarTestFeature(at, station.id, station.node))
		body := bytes.Replace(data, []byte("dkrom"), []byte(station.node), 1)
		body = bytes.Replace(body, radarDouble(55.173111), radarDouble(station.lat), 1)
		body = bytes.Replace(body, radarDouble(8.552), radarDouble(station.lon), 1)
		files[radarAPI+"download/"+station.node+"_"+at.Format("200601021504")+".vol.h5"] = string(body)
	}
	index := `{"features":[` + strings.Join(features, ",") + `]}`
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	s := testServer(t)
	var calls atomic.Int32
	missing := true
	s.radar.transport = feedTransport(func(r *http.Request) (int, string) {
		calls.Add(1)
		if r.Method != "GET" || !strings.Contains(r.UserAgent(), "Signage") {
			t.Errorf("unexpected radar request: %s %s %q", r.Method, r.URL, r.UserAgent())
		}
		if r.URL.String() == "https://opendataapi.dmi.dk/v1/radardata/collections/volume/items?scanType=fullRange&sortorder=datetime,DESC&limit=5" {
			return 200, index
		}
		if body, ok := files[r.URL.String()]; ok {
			if missing && strings.Contains(r.URL.Path, "dkbor_") {
				return 503, ""
			}
			return 200, body
		}
		t.Errorf("unexpected radar URL %s", r.URL)
		return 404, ""
	})
	if w := request(s, "HEAD", radarTestPath); w.Code != 200 || w.Body.Len() != 0 || calls.Load() != 0 {
		t.Fatal("HEAD must not trigger radar lookups or return a body")
	}
	results := make(chan *httptest.ResponseRecorder, 4)
	for range cap(results) {
		go func() { results <- request(s, "GET", radarTestPath) }()
	}
	var tag string
	for range cap(results) {
		w := <-results
		if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("X-Radar-Partial") != "true" ||
			w.Header().Get("Last-Modified") != at.Format(http.TimeFormat) || w.Header().Get("ETag") == "" ||
			tag != "" && tag != w.Header().Get("ETag") {
			t.Fatalf("unexpected partial radar response: %d %v", w.Code, w.Header())
		}
		tag = w.Header().Get("ETag")
	}
	if calls.Load() != 6 || s.radar.image.stations != 4 {
		t.Fatalf("wanted one index and five volume requests, got %d calls and %d stations", calls.Load(), s.radar.image.stations)
	}

	// Bornholm arrives late. The scan time stays the same, but its ETag
	// must change so kiosks replace the partial picture.
	missing = false
	refresh := func(tag string) *httptest.ResponseRecorder {
		s.radar.next = time.Time{}
		req := httptest.NewRequest("GET", radarTestPath, nil)
		req.Header.Set("If-None-Match", tag)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		return w
	}
	w := refresh(tag)
	if w.Code != 200 || calls.Load() != 8 || w.Header().Get("X-Radar-Partial") != "" || w.Header().Get("ETag") == tag ||
		w.Header().Get("Last-Modified") != at.Format(http.TimeFormat) || s.radar.image.stations != 5 {
		t.Fatalf("late station not added correctly: %d %v, %d calls", w.Code, w.Header(), calls.Load())
	}
	frame, err := png.Decode(bytes.NewReader(w.Body.Bytes()))
	if err != nil || frame.Bounds() != image.Rect(0, 0, 3072, 1536) {
		t.Fatalf("invalid radar image: %v", err)
	}
	for _, p := range []struct {
		name string
		x, y int
		want color.NRGBA
	}{
		{"Esbjerg, north of Rømø", 1152, 844, color.NRGBA{0, 85, 255, 255}},
		{"east of Rømø", 1242, 914, color.NRGBA{0, 170, 255, 255}},
		{"west of Rømø, dry below high echoes", 1078, 914, color.NRGBA{}},
		{"north of Bornholm", 2032, 851, color.NRGBA{0, 85, 255, 255}},
	} {
		if got := color.NRGBAModel.Convert(frame.At(p.x, p.y)); got != p.want {
			t.Errorf("%s color = %v, want %v", p.name, got, p.want)
		}
	}
	var hatches int
	for y := 0; y < 24; y++ {
		if _, _, _, a := frame.At(0, y).RGBA(); a != 0 {
			hatches++
		}
	}
	if hatches != 3 {
		t.Error("areas outside radar range should be hatched")
	}
	if unchanged := refresh(w.Header().Get("ETag")); unchanged.Code != 304 || unchanged.Body.Len() != 0 || calls.Load() != 9 {
		t.Fatal("unchanged scans should reuse all five sweeps and return 304")
	}
	index = `{"features":[]}`
	s.radar.next = time.Time{}
	if cached := request(s, "GET", radarTestPath); cached.Header().Get("X-Radar-Cached") != "true" || !bytes.Equal(cached.Body.Bytes(), w.Body.Bytes()) {
		t.Fatal("empty index did not preserve the last recent frame")
	}
	s.radar.image.observed = at.Add(-31 * time.Minute)
	if expired := request(s, "GET", radarTestPath); expired.Code != 503 || expired.Body.Len() != 0 {
		t.Fatal("served an expired scan during a radar outage")
	}
	if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
		t.Fatalf("unexpected temporary files: %v (%v)", entries, err)
	}
}

func TestRadarIndex(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 22, 0, 0, time.UTC)
	at := now.Add(-22 * time.Minute)
	valid := radarTestFeature(at, "60960", "dkrom")
	index := func(items ...string) radarCycle {
		return latestRadar([]byte(`{"features":[`+strings.Join(items, ",")+`]}`), now)
	}
	if got := index(valid); !got.observed.Equal(at) || got.files["dkrom"] != "dkrom_202601011200.vol.h5" {
		t.Fatal("expected full-range scan to remain valid between publications")
	}
	newer := radarTestFeature(at.Add(10*time.Minute), "06133", "dksam")
	if got := index(valid, newer, valid); len(got.files) != 1 || got.files["dksam"] == "" {
		t.Fatal("mixed observations from two scan cycles")
	}
	for name, frame := range map[string]string{
		"stale":         radarTestFeature(at.Add(-31*time.Minute), "60960", "dkrom"),
		"future":        radarTestFeature(at.Add(time.Hour), "60960", "dkrom"),
		"wrong station": radarTestFeature(at, "06133", "dkrom"),
		"doppler":       strings.Replace(valid, "fullRange", "doppler", 1),
		"external":      strings.Replace(valid, "dkrom", "https://example.org/", 1),
	} {
		if len(index(frame).files) != 0 {
			t.Errorf("accepted invalid index entry: %s", name)
		}
	}
}

func TestRadarSweep(t *testing.T) {
	data := radarTestVolume(t)
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s := readRadarSweep(data, "dkrom", at)
	if s == nil || s.elevation >= 0.5 || s.bins != 474 {
		t.Fatal("missing low sweep")
	}
	for ray, want := range map[int]byte{0: 5, 90: 3, 180: 255, 270: 0} {
		if got := s.levels[ray*s.bins+50]; got != want {
			t.Errorf("ray %d: got %d want %d", ray, got, want)
		}
	}
	if readRadarSweep(data, "dkste", at) != nil || readRadarSweep(data, "dkrom", at.Add(time.Minute)) != nil {
		t.Fatal("accepted wrong station or scan time")
	}
	for name, bad := range map[string][]byte{
		"truncated":        data[:256],
		"wrong quantity":   bytes.ReplaceAll(data, []byte("DBZH"), []byte("VRAD")),
		"only high sweeps": bytes.Replace(data, radarDouble(0.4943849999999965), radarDouble(4.8), 1),
	} {
		if readRadarSweep(bad, "dkrom", at) != nil {
			t.Errorf("accepted invalid volume: %s", name)
		}
	}
}

func TestRadarProjection(t *testing.T) {
	// Reference rays and range bins from WGS84 geodesics originating at
	// Rømø, with standard refraction for its 0.494° elevation.
	s := &radarSweep{lat: 55.173111, lon: 8.552, elevation: 0.494385, bins: 474, levels: make([]byte, 360*474)}
	for _, p := range []struct {
		name     string
		lat, lon float64
		ray, bin int
	}{
		{"Esbjerg harbour", 55.4606, 8.4431, 348, 64},
		{"Esbjerg airport", 55.5281, 8.5627, 1, 78},
		{"North Sea", 56.2, 6, 307, 393},
		{"south-east", 54.807, 9.344, 128, 129},
	} {
		clear(s.levels)
		s.levels[p.ray*s.bins+p.bin] = 4
		point := newRadarSite(&radarSweep{lat: p.lat, lon: p.lon}).origin
		if got := radarSample([]radarSite{newRadarSite(s)}, point); got != 4 {
			t.Errorf("%s missed ray %d bin %d", p.name, p.ray, p.bin)
		}
	}
}

func TestRadarOverlap(t *testing.T) {
	// Esbjerg has both a nearby low beam and a more distant higher one.
	point := newRadarSite(&radarSweep{lat: 55.46, lon: 8.44}).origin
	station := func(lat, lon float64, level byte) radarSite {
		return newRadarSite(&radarSweep{lat: lat, lon: lon, elevation: .5, bins: 474, levels: bytes.Repeat([]byte{level}, 360*474)})
	}
	far := station(55.8119, 10.5853, 5)
	for near, want := range map[byte]byte{0: 0, 2: 2, 255: 5} {
		close := station(55.173111, 8.552, near)
		for _, sites := range [][]radarSite{{far, close}, {close, far}} {
			if got := radarSample(sites, point); got != want {
				t.Errorf("near %d: got %d, want %d", near, got, want)
			}
		}
	}
}

func TestRadarLevels(t *testing.T) {
	levels := radarLevels(.5, -32)
	for i, code := range []int{62, 69, 88, 111, 133, 148} {
		if levels[code-1] != byte(i) || levels[code] != byte(i+1) {
			t.Errorf("unexpected rain level boundary at code %d", code)
		}
	}
	if levels[0] != 0 || levels[255] != 255 {
		t.Error("dry readings and missing data must remain distinct")
	}
}
