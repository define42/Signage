package main

import (
	"encoding/xml"
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSharedTrafficColors(t *testing.T) {
	css := request(testServer(t), "GET", "/screen/screen.css").Body.String()
	for role, code := range map[string]int{"passenger": 60, "cargo": 70, "private": 37} {
		color := vesselColor(code)
		if !strings.Contains(css, fmt.Sprintf(`[data-role="%s"] { --aircraft-color: %s }`, role, color)) {
			t.Errorf("%s aircraft should match the ship color %s", role, color)
		}
	}
}

func TestVesselColors(t *testing.T) {
	page := request(testServer(t), "GET", "/screen2").Body.String()
	for name, codes := range map[string][]int{
		"Cargo": {70, 79}, "Passenger": {60, 69}, "Tanker": {80, 89},
		"Fishing": {30}, "Pleasure": {36, 37}, "Other": {0, 31, 35, 38, 90},
	} {
		for _, code := range codes {
			color := vesselColor(code)
			if !strings.Contains(page, `fill="`+color+`"`) {
				t.Errorf("missing legend color for %d", code)
			}
			for _, entry := range vesselTypes {
				if entry.Color == color && entry.Name != name {
					t.Errorf("AIS code %d mapped to %q, want %q", code, entry.Name, name)
				}
			}
		}
	}
}

func TestVesselMarker(t *testing.T) {
	now := time.Now().UTC()
	var f vesselFeature
	f.Geometry.Type = "Point"
	f.Geometry.Coordinates = []float64{11.4, 56.15}
	p := &f.Properties
	p.Kind, p.Source, p.Seen = "vessel", "station:example", now.Format(time.RFC3339)
	p.Length, p.Heading, p.COG = 12, new(0.0), new(120.5)
	small, ok := f.marker(now)
	if !ok || small.direction == nil || *small.direction != 0 ||
		math.Abs(small.x-17421.65) > 0.01 || math.Abs(small.y-10179.27) > 0.01 {
		t.Fatalf("wrong projection or true north heading: %+v", small)
	}
	p.Length, p.Heading = 240, new(511.0)
	large, ok := f.marker(now)
	if !ok || large.direction == nil || *large.direction != 120.5 || large.size <= small.size {
		t.Fatalf("wrong size or course fallback: %+v", large)
	}
	p.Length, p.Bow, p.Stern = 0, 220, 20
	p.Heading, p.COG = nil, new(360.0)
	if m, ok := f.marker(now); !ok || m.size != large.size || m.direction != nil {
		t.Fatalf("missing heading or length: %+v", m)
	}
	p.Bow, p.Stern, p.COG = 0, 0, nil
	if m, ok := f.marker(now); !ok || m.size <= 0 || m.direction != nil {
		t.Fatalf("missing dimensions and course: %+v", m)
	}
	if _, ok := f.marker(now.Add(6 * time.Minute)); ok {
		t.Error("displayed a stale report")
	}
	p.Source = "unknown"
	if _, ok := f.marker(now); ok {
		t.Error("displayed a source without attribution")
	}
}

func TestVesselEndpoint(t *testing.T) {
	s := testServer(t)
	var calls int
	s.vessels.transport = feedTransport(func(r *http.Request) (int, string) {
		calls++
		return http.StatusOK, fmt.Sprintf(`{"type":"FeatureCollection","features":[
			{"geometry":{"type":"Point","coordinates":[12.6,55.7]},"properties":{"kind":"vessel","seen":"%[1]s","source":"aishub","type":70,"name":"SECRET","mmsi":123456789,"length":200,"heading":90,"cog":180}},
			{"geometry":{"type":"Point","coordinates":[10.1,56]},"properties":{"kind":"vessel","seen":"%[1]s","source":"udp:example","type":30}},
			{"geometry":{"type":"Point","coordinates":[12.8,56]},"properties":{"kind":"aton","seen":"%[1]s","source":"aishub"}},
			{"geometry":{"type":"Point","coordinates":[70,40]},"properties":{"kind":"vessel","seen":"%[1]s","source":"aishub"}}
		]}`, time.Now().UTC().Format(time.RFC3339))
	})
	const path = "/screen/vessels.svg"
	request(s, "GET", "/screen/2/")
	if w := request(s, "HEAD", path); w.Code != 200 || w.Body.Len() != 0 || calls != 0 {
		t.Fatal("page version checks and HEAD must not trigger AIS lookups")
	}
	w := request(s, "GET", path)
	body := w.Body.String()
	var svg struct {
		Arrows []struct {
			Transform string `xml:"transform,attr"`
		} `xml:"use"`
		Dots []struct{} `xml:"circle"`
	}
	if w.Code != 200 || calls != 1 || w.Header().Get("Cache-Control") != "no-store" ||
		xml.Unmarshal(w.Body.Bytes(), &svg) != nil || len(svg.Arrows) != 1 || len(svg.Dots) != 1 ||
		!strings.Contains(svg.Arrows[0].Transform, "rotate(90.0)") {
		t.Fatalf("unexpected overlay: %d %v %s", w.Code, w.Header(), body)
	}
	for _, unwanted := range []string{"<text", "<title", "SECRET", "123456789", "properties", "coordinates"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("unexpected vessel details: %s", unwanted)
		}
	}
}
