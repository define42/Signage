package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNearbyAircraft(t *testing.T) {
	const sample = `{"ac":[
		{"hex":"AA00B1","lat":56.15,"lon":15.4,"seen_pos":1,"alt_baro":25000},
		{"hex":"000002","lat":57.15,"lon":11.4,"seen_pos":1,"alt_baro":800},
		{"hex":"aa00b1","lat":56.15,"lon":12.8,"seen_pos":0,"alt_baro":25000},
		{"hex":"invalid","lat":56,"lon":11,"seen_pos":1,"alt_baro":3500},
		{"hex":"~abc123","lat":56,"lon":11,"seen_pos":1,"alt_baro":300},
		{"hex":"cc0001","lat":56,"lon":11,"seen_pos":1,"alt_baro":"ground"},
		{"hex":"cc0002","lat":56,"lon":11,"seen_pos":0,"alt_baro":0},
		{"hex":"cc0003","lat":56,"lon":11,"seen_pos":61,"alt_baro":3500},
		{"hex":"cc0004","lat":56,"lon":11,"alt_baro":3500},
		{"hex":"cc0005","lat":56,"lon":19,"seen_pos":1,"alt_baro":3500},
		{"hex":"cc0006","lat":54,"lon":11,"seen_pos":1,"alt_baro":3500}
	]}`
	if got := nearbyAircraft([]byte(sample)); !slices.Equal(got, []string{"aa00b1", "000002"}) {
		t.Fatalf("unexpected aircraft or distance order: %v", got)
	}
	var rows []string
	for i := 55; i >= 1; i-- {
		rows = append(rows, fmt.Sprintf(`{"hex":"%06d","lat":56.15,"lon":11.%03d,"seen_pos":2,"alt_baro":10000}`, i, 400+i))
	}
	got := nearbyAircraft([]byte(`{"ac":[` + strings.Join(rows, ",") + `]}`))
	if len(got) != 48 || got[0] != "000001" || got[47] != "000048" {
		t.Fatalf("expected 48 nearest aircraft, got %v", got)
	}
}

func TestSharedAircraftLookup(t *testing.T) {
	var calls atomic.Int32
	c := aircraftCache{transport: feedTransport(func(r *http.Request) (int, string) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.String() != aircraftURL {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		return 200, `{"ac":[{"hex":"AbC123","lat":56,"lon":11,"seen_pos":2,"alt_baro":3000}]}`
	})}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			w := httptest.NewRecorder()
			c.serve(w)
			if w.Header().Get("Content-Type") != "application/json" || w.Body.String() != "[\"abc123\"]\n" {
				t.Errorf("unexpected response %v %q", w.Header(), w.Body)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("made %d requests", calls.Load())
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
		{200, "bad JSON", "", 4 * time.Minute},
		{200, `{"ac":[{"hex":"abc123","lat":56,"lon":11,"seen_pos":1,"alt_baro":3000}]}` + strings.Repeat(" ", 2<<20), "", 4 * time.Minute},
		{302, "", "", 4 * time.Minute},
		{503, "", "", 4 * time.Minute},
		{429, "", "60", 4 * time.Minute},
		{429, "", "1800", 30 * time.Minute},
		{429, "", now.Add(time.Hour).Format(http.TimeFormat), time.Hour},
	} {
		calls := 0
		c := aircraftCache{ids: []string{"abc123"}, transport: aircraftTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			h := make(http.Header)
			h.Set("Retry-After", tc.retry)
			h.Set("Location", "https://example.org")
			return &http.Response{StatusCode: tc.code, Header: h, Request: r, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})}
		for range 2 {
			w := httptest.NewRecorder()
			c.serve(w)
			if w.Code != http.StatusOK || w.Body.String() != "[]\n" {
				t.Errorf("HTTP %d: unexpected fallback %d, %q", tc.code, w.Code, w.Body)
			}
		}
		if calls != 1 || c.next.Before(now.Add(tc.wait)) {
			t.Errorf("HTTP %d: made %d attempts, retry scheduled at %v", tc.code, calls, c.next)
		}
	}
}
