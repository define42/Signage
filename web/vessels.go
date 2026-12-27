package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

type vesselType struct {
	first, last int
	Name, Color string
}

// AIS ship type codes, in legend order. The last entry catches missing codes.
var vesselTypes = []vesselType{
	{60, 69, "Passenger", "#36a3ff"},
	{70, 79, "Cargo", "#45ec88"},
	{80, 89, "Tanker", "#ff5059"},
	{30, 30, "Fishing", "#ff972b"},
	{36, 37, "Pleasure", "#cd88ff"},
	{0, 0, "Other", "#fff"},
}

func vesselColor(code int) string {
	for _, t := range vesselTypes {
		if code >= t.first && code <= t.last {
			return t.Color
		}
	}
	return vesselTypes[len(vesselTypes)-1].Color
}

type vesselFeature struct {
	Geometry struct {
		Type        string
		Coordinates []float64
	}
	Properties struct {
		Kind, Source, Seen string
		Type               int
		Length             float64
		Bow                float64 `json:"to_bow"`
		Stern              float64 `json:"to_stern"`
		Heading, COG       *float64
	}
}

type vesselMarker struct {
	x, y, size float64
	direction  *float64
	color      string
}

func (f vesselFeature) marker(now time.Time) (vesselMarker, bool) {
	p, xy := f.Properties, f.Geometry.Coordinates
	if p.Kind != "vessel" || f.Geometry.Type != "Point" || len(xy) < 2 ||
		xy[0] < 4.9 || xy[0] > 17.9 || xy[1] < 54.1 || xy[1] > 58.12 {
		return vesselMarker{}, false
	}
	// Only include sources covered by the map's display credits.
	source, _, _ := strings.Cut(p.Source, ":")
	switch source {
	case "aishub", "station", "udp", "barentswatch", "kystverket", "digitraffic":
	default:
		return vesselMarker{}, false
	}
	seen, err := time.Parse(time.RFC3339, p.Seen)
	if err != nil || now.Sub(seen) > 5*time.Minute || seen.Sub(now) > time.Minute {
		return vesselMarker{}, false
	}

	// Project into zoom-7 Web Mercator pixels. GeoJSON stores longitude first.
	const world = 256 * 128
	x := (xy[0] + 180) / 360 * world
	y := (1 - math.Asinh(math.Tan(xy[1]*math.Pi/180))/math.Pi) / 2 * world
	length := p.Length
	if length <= 0 && p.Bow > 0 && p.Stern > 0 {
		length = p.Bow + p.Stern
	}
	if length <= 0 {
		length = 25
	}
	// Compress the range so small craft remain visible and large ships fit in port.
	size := 4.5 + 0.65*math.Sqrt(min(length, 450))
	m := vesselMarker{x: x, y: y, size: size, color: vesselColor(p.Type)}
	for _, bearing := range []*float64{p.Heading, p.COG} {
		if bearing != nil && *bearing >= 0 && *bearing < 360 {
			m.direction = bearing
			break
		}
	}
	return m, true
}

// Return a picture only. Never send vessel records or identifiers to the kiosk.
func vesselOverlay(data []byte, now time.Time) []byte {
	var feed struct {
		Type     string
		Features []vesselFeature
	}
	if json.Unmarshal(data, &feed) != nil || feed.Type != "FeatureCollection" || feed.Features == nil {
		return nil
	}
	markers := make([]vesselMarker, 0, len(feed.Features))
	for _, f := range feed.Features {
		if marker, ok := f.marker(now); ok {
			markers = append(markers, marker)
		}
	}
	// Leave larger vessels visible in crowded harbours.
	slices.SortFunc(markers, func(a, b vesselMarker) int {
		return cmp.Compare(a.size, b.size)
	})
	// Six by four tiles starting at (65, 38). See positionVessels in screen.js.
	var svg bytes.Buffer
	svg.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="16640 9728 1536 1024" stroke="#081d30" stroke-linejoin="round"><defs><path id="bow" d="M0 -7L4 6L0 4L-4 6Z"/></defs>`)
	for _, m := range markers {
		if m.direction == nil {
			fmt.Fprintf(&svg, `<circle cx="%.1f" cy="%.1f" r="%.1f" fill="%s" stroke-width=".8"/>`, m.x, m.y, m.size*.29, m.color)
		} else {
			fmt.Fprintf(&svg, `<use href="#bow" transform="translate(%.1f %.1f) rotate(%.1f) scale(%.3f)" fill="%s"/>`, m.x, m.y, *m.direction, m.size/13, m.color)
		}
	}
	svg.WriteString("</svg>")
	return svg.Bytes()
}
