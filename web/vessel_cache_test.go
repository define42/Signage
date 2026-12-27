package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const emptyVesselFeed = `{"type":"FeatureCollection","features":[]}`

func TestSharedVesselLookup(t *testing.T) {
	var calls atomic.Int32
	c := vesselCache{token: "test-token", transport: feedTransport(func(r *http.Request) (int, string) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.URL.String() != vesselURL ||
			r.Header.Get("Authorization") != "Bearer test-token" || !strings.Contains(r.UserAgent(), "define42/Signage") {
			t.Errorf("unexpected vessel request: %s %s %v", r.Method, r.URL, r.Header)
		}
		return http.StatusOK, emptyVesselFeed
	})}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			w := httptest.NewRecorder()
			c.serve(w)
			_, err := http.ParseTime(w.Header().Get("Last-Modified"))
			if err != nil || w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/svg+xml" ||
				!strings.Contains(w.Body.String(), "<svg") || strings.Contains(w.Body.String(), "FeatureCollection") {
				t.Errorf("unexpected response: %d %v %q", w.Code, w.Header(), w.Body)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 1 || c.next.Sub(c.updated) != 30*time.Second {
		t.Fatalf("made %d requests, cached for %v", calls.Load(), c.next.Sub(c.updated))
	}
}

func TestVesselLookupFailure(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	for _, tc := range []struct {
		code        int
		body, retry string
		wait        time.Duration
	}{
		{200, "bad JSON", "", 30 * time.Second},
		{200, emptyVesselFeed + strings.Repeat(" ", 4<<20), "", 30 * time.Second},
		{302, "", "", 30 * time.Second},
		{429, "", "10", 30 * time.Second},
		{429, "", "90", 90 * time.Second},
		{503, "", now.Add(time.Hour).Format(http.TimeFormat), time.Hour},
	} {
		calls := 0
		c := vesselCache{svg: []byte("<svg/>"), transport: aircraftTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if _, ok := r.Header["Authorization"]; ok {
				t.Error("anonymous lookup included credentials")
			}
			h := make(http.Header)
			h.Set("Location", "https://example.org")
			h.Set("Retry-After", tc.retry)
			return &http.Response{StatusCode: tc.code, Header: h, Request: r, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})}
		for range 2 {
			w := httptest.NewRecorder()
			c.serve(w)
			if w.Code != http.StatusServiceUnavailable || w.Body.Len() != 0 || w.Header().Get("Last-Modified") != "" {
				t.Errorf("HTTP %d: unexpected fallback %d, %q", tc.code, w.Code, w.Body)
			}
		}
		if calls != 1 || c.next.Before(now.Add(tc.wait)) {
			t.Errorf("HTTP %d: made %d attempts, retry scheduled at %v", tc.code, calls, c.next)
		}
	}
}
