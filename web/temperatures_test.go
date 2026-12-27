package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestTemperaturesEndpoint(t *testing.T) {
	const path = "/screen/temperatures.json"
	s := testServer(t)
	now := time.Now().UTC().Truncate(time.Second)
	air := func(age int, value string) string {
		return fmt.Sprintf(`{"geometry":{"type":"Point","coordinates":[9.8505,57.0963]},
			"properties":{"parameterId":"temp_dry","stationId":"06030","value":%s,"observed":%q}}`,
			value, now.Add(-time.Duration(age)*time.Minute).Format(time.RFC3339))
	}
	water := fmt.Sprintf(`{"geometry":{"type":"Point","coordinates":[10.2226,56.1466]},
		"properties":{"parameterId":"tw","stationId":"22333","value":6.2,"observed":%q}}`, now.Format(time.RFC3339))
	const collection = `{"type":"FeatureCollection","features":[%s]}`
	var calls atomic.Int32
	s.temperatures.transport = feedTransport(func(r *http.Request) (int, string) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "opendataapi.dmi.dk" {
			t.Errorf("unexpected DMI request %s %s", r.Method, r.URL)
		}
		switch r.URL.Path + "?" + r.URL.Query().Get("parameterId") {
		case "/v2/metObs/collections/observation/items?temp_dry":
			return 200, fmt.Sprintf(collection, strings.Join([]string{air(20, "-2"), air(5, "0"), air(10, "1")}, ","))
		case "/v2/oceanObs/collections/observation/items?tw":
			return 200, fmt.Sprintf(collection, water)
		default:
			t.Errorf("unexpected observation URL %s", r.URL)
			return 404, ""
		}
	})
	if w := request(s, "HEAD", path); w.Code != 200 || w.Body.Len() != 0 || calls.Load() != 0 {
		t.Fatal("HEAD must not trigger temperature lookups or return a body")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			w := request(s, "GET", path)
			var readings []struct {
				Kind, Name string
				Lat, Lon   float64
				Celsius    *float64
				Observed   time.Time
			}
			if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" ||
				json.Unmarshal(w.Body.Bytes(), &readings) != nil || len(readings) != 2 {
				t.Errorf("unexpected temperatures: %d %v %s", w.Code, w.Header(), w.Body)
				return
			}
			a, b := readings[0], readings[1]
			if a.Kind == "water" {
				a, b = b, a
			}
			if a.Kind != "air" || a.Name != "Aalborg" || a.Lat != 57.0963 || a.Lon != 9.8505 ||
				a.Celsius == nil || *a.Celsius != 0 || !a.Observed.Equal(now.Add(-5*time.Minute)) ||
				b.Kind != "water" || b.Name != "Aarhus Havn" || b.Lat != 56.1466 || b.Lon != 10.2226 ||
				b.Celsius == nil || *b.Celsius != 6.2 || !b.Observed.Equal(now) {
				t.Errorf("incorrect readings: %s", w.Body)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 2 || s.temperatures.next.Before(now.Add(10*time.Minute)) ||
		s.temperatures.next.After(time.Now().Add(10*time.Minute)) {
		t.Fatalf("made %d requests, next lookup at %v", calls.Load(), s.temperatures.next)
	}
	s.temperatures.next = time.Time{}
	s.temperatures.transport = feedTransport(func(*http.Request) (int, string) { return 503, "" })
	if w := request(s, "GET", path); w.Code != 200 || !strings.Contains(w.Body.String(), "Aarhus Havn") {
		t.Errorf("refresh failed to preserve recent observations: %d %s", w.Code, w.Body)
	}

	for _, tc := range []struct {
		features string
		status   int
	}{
		{air(5, "-2"), 200},
		{air(46, "7") + "," + air(1, "null") + "," + air(2, "101"), 503},
		{"", 503},
	} {
		s := testServer(t)
		s.temperatures.transport = feedTransport(func(r *http.Request) (int, string) {
			if tc.features == "" || r.URL.Query().Get("parameterId") == "tw" {
				return http.StatusServiceUnavailable, ""
			}
			return 200, fmt.Sprintf(collection, tc.features)
		})
		w := request(s, "GET", path)
		var got []temperature
		if w.Code != tc.status || json.Unmarshal(w.Body.Bytes(), &got) != nil ||
			tc.status == 503 && strings.TrimSpace(w.Body.String()) != "[]" ||
			tc.status == 200 && (len(got) != 1 || got[0].Name != "Aalborg" || got[0].Celsius != -2) {
			t.Errorf("unexpected fallback: %d %s", w.Code, w.Body)
		}
	}
}
