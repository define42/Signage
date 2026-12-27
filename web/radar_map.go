package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"maps"
	"math"
	"slices"
)

// Palette index 0 is dry, 1–6 are increasing rain rates and 7 is the
// translucent line used to distinguish missing coverage from dry weather.
var radarColors = color.Palette{
	color.Transparent,
	color.RGBA{145, 228, 255, 255}, color.RGBA{94, 215, 255, 255},
	color.RGBA{0, 170, 255, 255}, color.RGBA{0, 128, 255, 255},
	color.RGBA{0, 85, 255, 255}, color.RGBA{122, 0, 135, 255},
	color.NRGBA{18, 30, 45, 80},
}

const (
	radians             = math.Pi / 180
	eccentricitySquared = 0.0066943799901413165
)

// Earth-centred WGS84 coordinates in metres. Latitude only changes by
// row and longitude by column, so we can reuse the trigonometric terms.
type radarPoint struct{ x, y, z float64 }

func radarRow(lat float64) (radius, z float64) {
	s, c := math.Sincos(lat * radians)
	n := 6378137 / math.Sqrt(1-eccentricitySquared*s*s)
	return n * c, n * (1 - eccentricitySquared) * s
}

type radarSite struct {
	*radarSweep
	origin, east, north    radarPoint
	curvatureE, curvatureN float64
	tilt                   float64
}

func newRadarSite(s *radarSweep) radarSite {
	sinLat, cosLat := math.Sincos(s.lat * radians)
	sinLon, cosLon := math.Sincos(s.lon * radians)
	r, z := radarRow(s.lat)
	// Reciprocals of the prime vertical and meridional radii of curvature.
	k := cosLat / r
	return radarSite{
		radarSweep: s,
		origin:     radarPoint{r * cosLon, r * sinLon, z},
		east:       radarPoint{-sinLon, cosLon, 0},
		north:      radarPoint{-sinLat * cosLon, -sinLat * sinLon, cosLat},
		curvatureE: k,
		curvatureN: k * (1 - eccentricitySquared*sinLat*sinLat) / (1 - eccentricitySquared),
		tilt:       s.elevation * radians,
	}
}

func radarSample(sites []radarSite, p radarPoint) byte {
	// Prefer the nearest valid sweep, including a dry measurement. A
	// more distant beam samples higher air and may see precipitation aloft.
	closest := 240000.0 * 240000
	level := byte(255)
	for i := range sites {
		s := &sites[i]
		dx, dy, dz := p.x-s.origin.x, p.y-s.origin.y, p.z-s.origin.z
		east := dx*s.east.x + dy*s.east.y
		north := dx*s.north.x + dy*s.north.y + dz*s.north.z
		dist2 := east*east + north*north
		if dist2 >= closest || dist2 == 0 {
			continue
		}
		// Use the ellipsoid's curvature in this direction (Euler's formula)
		// to convert tangent-plane distance to ground arc. Correct the
		// bearing for the different east and north curvatures to first order.
		bend := east*east*s.curvatureE + north*north*s.curvatureN
		k := bend / dist2
		arc := math.Asin(math.Sqrt(dist2)*k) / k
		east *= 1 + bend*s.curvatureE/6
		north *= 1 + bend*s.curvatureN/6
		// Range along the tilted beam using standard 4/3 Earth refraction.
		const effectiveRadius = 4.0 * 6371000 / 3
		angle := arc / effectiveRadius
		slant := effectiveRadius * math.Sin(angle) / math.Cos(s.tilt+angle)
		bin := int(slant/500) - 1 // first 500 m gate starts at 0.5 km
		if bin < 0 || bin >= s.bins {
			continue
		}
		ray := (int(math.Round(math.Atan2(east, north)/radians)) + 360) % 360
		if v := s.levels[ray*s.bins+bin]; v != 255 {
			level, closest = v, dist2
		}
	}
	return level
}

func projectRadar(sweeps map[string]*radarSweep) []byte {
	// Keep station order deterministic for points equidistant from two radars.
	sites := make([]radarSite, 0, len(sweeps))
	for _, node := range slices.Sorted(maps.Keys(sweeps)) {
		sites = append(sites, newRadarSite(sweeps[node]))
	}
	// The same zoom-6 Web Mercator extent as drawMap, at 3x resolution.
	const tile = 3 * 256
	const world = 64 * tile
	img := image.NewPaletted(image.Rect(0, 0, 4*tile, 2*tile), radarColors)
	var columns [4 * tile]struct{ sin, cos float64 }
	for x := range columns {
		columns[x].sin, columns[x].cos = math.Sincos((float64(x) + 0.5) * 2 * math.Pi / world)
	}
	for y := range img.Rect.Dy() {
		mercatorY := math.Pi * (1 - 2*(19*tile+float64(y)+0.5)/world)
		r, z := radarRow(math.Atan(math.Sinh(mercatorY)) / radians)
		row := img.Pix[y*img.Stride:]
		for x, lon := range columns {
			level := radarSample(sites, radarPoint{r * lon.cos, r * lon.sin, z})
			if level != 255 {
				row[x] = level
			} else if (x+y)%24 < 3 {
				row[x] = 7
			}
		}
	}
	var buf bytes.Buffer
	if png.Encode(&buf, img) != nil {
		return nil
	}
	return buf.Bytes()
}
