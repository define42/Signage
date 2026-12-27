package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAircraftIconScale(t *testing.T) {
	// Model dimensions take precedence over even a contradictory category.
	previous := 0.0
	for _, code := range []string{"C172", "AT76", " a320 ", "B738", "A359", "B77W", "A388"} {
		scale := aircraftIconScale(code, "A5")
		if scale < 0.65 || scale > 1.6 || scale <= previous {
			t.Errorf("%s scale %v out of range or not larger than %v", code, scale, previous)
		}
		previous = scale
	}
	for _, tc := range []struct {
		model, category string
		want            float64
	}{
		{"A320", "A1", 1},
		{"", "A2", 0.8},
		{"ZZZZ", "a5", 1.4},
		{"", "A7", 0.7},
		{"ZZZZ", "A0", 1},
		{"", "", 1},
	} {
		if got := aircraftIconScale(tc.model, tc.category); got != tc.want {
			t.Errorf("scale for %q / %q = %v, want %v", tc.model, tc.category, got, tc.want)
		}
	}
}

func TestAircraftRole(t *testing.T) {
	for _, tc := range []struct {
		model, category, flight string
		flags                   uint
		want                    string
	}{
		{"EC35", "A7", "", 5, "military"},
		{"F16", "A6", "", 0, "military"},
		{"", "a7", "SAS123", 0, "helicopter"},
		{" r44 ", "", "", 0, "helicopter"},
		{"BLCF", "A5", "", 0, "cargo"},
		{"B763", "A5", " fdx42 ", 0, "cargo"},
		{"B763", "A5", "SAS123", 2, "passenger"},
		{"B763", "A5", "FDXYZ", 0, "unknown"},
		{"B77L", "A5", "QTR123", 0, "unknown"},
		{"A20N", "A3", "", 0, "passenger"},
		{"A320", "A3", "NJE3AB", 0, "private"},
		{"C172", "A1", "", 0, "private"},
		{"", "A6", "", 0, "unknown"},
		{"", "", "", 0, "unknown"},
	} {
		if got := aircraftRole(tc.model, tc.category, tc.flight, tc.flags); got != tc.want {
			t.Errorf("role for %+v = %q", tc, got)
		}
	}
}

func TestNearbyAircraft(t *testing.T) {
	const sample = `{"ac":[
		{"hex":"AA00B1","lat":56.15,"lon":15.4,"seen_pos":1,"alt_baro":25000},
		{"hex":"000002","category":"A1","lat":57.15,"lon":11.4,"seen_pos":1,"alt_baro":800,"gs":0,"track":0},
		{"hex":"aa00b1","flight":" SAS123  ","t":"B748","category":"A5","lat":56.15,"lon":12.8,"seen_pos":0,"alt_baro":25000,"gs":501.4,"track":183.2},
		{"hex":"aa00b1","lat":56.15,"lon":15.4,"seen_pos":1,"alt_baro":3500},
		{"hex":"invalid","lat":56,"lon":11,"seen_pos":1,"alt_baro":3500},
		{"hex":"~abc123","lat":56,"lon":11,"seen_pos":1,"alt_baro":300},
		{"hex":"cc0001","lat":56,"lon":11,"seen_pos":1,"alt_baro":"ground"},
		{"hex":"cc0002","lat":56,"lon":11,"seen_pos":0,"alt_baro":0},
		{"hex":"cc0003","lat":56,"lon":11,"seen_pos":61,"alt_baro":3500},
		{"hex":"cc0004","lat":56,"lon":11,"alt_baro":3500},
		{"hex":"cc0005","lat":56,"lon":19,"seen_pos":1,"alt_baro":3500},
		{"hex":"cc0006","lat":54,"lon":11,"seen_pos":1,"alt_baro":3500}
	]}`
	want := []aircraft{
		{Role: "passenger", IconScale: 1.5, Hex: "aa00b1", Flight: "SAS123", Lat: 56.15, Lon: 12.8, Track: new(183.2), Altitude: 7620, Speed: new(929)},
		{Role: "unknown", IconScale: 0.65, Hex: "000002", Lat: 57.15, Lon: 11.4, Track: new(0.0), Altitude: 244, Speed: new(0)},
	}
	if got := nearbyAircraft([]byte(sample)); !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected aircraft: %+v", got)
	}
	var rows []string
	for i := 55; i >= 1; i-- {
		rows = append(rows, fmt.Sprintf(`{"hex":"%06d","lat":56.15,"lon":11.%03d,"seen_pos":2,"alt_baro":10000}`, i, 400+i))
	}
	got := nearbyAircraft([]byte(`{"ac":[` + strings.Join(rows, ",") + `]}`))
	if len(got) != len(rows) {
		t.Fatalf("expected all %d aircraft, got %d", len(rows), len(got))
	}
}

func TestSharedAircraftLookup(t *testing.T) {
	var calls atomic.Int32
	c := aircraftCache{transport: feedTransport(func(r *http.Request) (int, string) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.String() != aircraftURL {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		return 200, `{"ac":[{"hex":"AbC123","flight":"  ","lat":56,"lon":11,"seen_pos":2,"alt_baro":3000}]}`
	})}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			w := httptest.NewRecorder()
			c.serve(w)
			if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/json" ||
				strings.TrimSpace(w.Body.String()) != `[{"role":"unknown","iconScale":1,"hex":"abc123","lat":56,"lon":11,"altitude":914}]` {
				t.Errorf("unexpected response %v %q", w.Header(), w.Body)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 1 || c.next.Sub(c.updated) != 3*time.Minute {
		t.Fatalf("made %d requests, cached for %v", calls.Load(), c.next.Sub(c.updated))
	}
}

func TestEmptyAircraftLookup(t *testing.T) {
	c := aircraftCache{transport: feedTransport(func(r *http.Request) (int, string) {
		return 200, `{"ac":[]}`
	})}
	w := httptest.NewRecorder()
	c.serve(w)
	if w.Code != http.StatusOK || w.Body.String() != "[]\n" || w.Header().Get("Last-Modified") == "" {
		t.Fatalf("unexpected empty response: %d %v %q", w.Code, w.Header(), w.Body)
	}
}

type aircraftTransport func(*http.Request) (*http.Response, error)

func (f aircraftTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestAircraftFallback(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	for _, tc := range []struct {
		code        int
		body, retry string
		wait        time.Duration
	}{
		{200, "bad JSON", "", 3 * time.Minute},
		{200, `{}`, "", 3 * time.Minute},
		{200, `{"ac":[{"hex":"abc123","lat":56,"lon":11,"seen_pos":1,"alt_baro":3000}]}` + strings.Repeat(" ", 2<<20), "", 3 * time.Minute},
		{302, "", "", 3 * time.Minute},
		{503, "", "", 3 * time.Minute},
		{429, "", "60", 3 * time.Minute},
		{429, "", "1800", 30 * time.Minute},
		{429, "", now.Add(time.Hour).Format(http.TimeFormat), time.Hour},
	} {
		calls := 0
		c := aircraftCache{planes: []aircraft{{Hex: "abc123"}}, transport: aircraftTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			h := make(http.Header)
			h.Set("Retry-After", tc.retry)
			h.Set("Location", "https://example.org")
			return &http.Response{StatusCode: tc.code, Header: h, Request: r, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})}
		for range 2 {
			w := httptest.NewRecorder()
			c.serve(w)
			if w.Code != http.StatusServiceUnavailable || w.Body.String() != "[]\n" || w.Header().Get("Last-Modified") != "" {
				t.Errorf("HTTP %d: unexpected fallback %d, %q", tc.code, w.Code, w.Body)
			}
		}
		if calls != 1 || c.next.Before(now.Add(tc.wait)) {
			t.Errorf("HTTP %d: made %d attempts, retry scheduled at %v", tc.code, calls, c.next)
		}
	}
}
