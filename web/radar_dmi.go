package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"time"

	"github.com/scigolib/hdf5"
)

// DMI's ODIM composite is a 500 m grid in oblique stereographic coordinates.
// The upper-left metadata identifies the centre of the first sample.
const (
	dmiWidth      = 1984
	dmiHeight     = 1728
	dmiProjection = "+proj=stere +ellps=WGS84 +lat_0=56 +lon_0=10.5666 +lat_ts=56"
)

func radarPicture(data []byte, observed time.Time) []byte {
	if len(data) == 0 {
		return nil
	}
	// The pure-Go HDF5 reader opens files by name. Both Compose deployments
	// use a bounded tmpfs so no raw scans are kept on disk.
	tmp, err := os.CreateTemp("", "signage-radar-*.h5")
	if err != nil {
		return nil
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if tmp.Close() != nil || err != nil {
		return nil
	}
	file, err := hdf5.Open(tmp.Name())
	if err != nil {
		return nil
	}
	defer file.Close()
	// Dataset.Read expands each uint8 sample to a float64.
	file.SetReadLimit(32 << 20)
	var grid *hdf5.Dataset
	attrs := make(map[string]any)
	file.Walk(func(path string, obj hdf5.Object) {
		switch path {
		case "/dataset1/data1/data":
			grid, _ = obj.(*hdf5.Dataset)
		case "/what/", "/how/", "/where/", "/dataset1/data1/":
			group, ok := obj.(*hdf5.Group)
			if !ok {
				return
			}
			fields, err := group.Attributes()
			if err != nil {
				return
			}
			for _, a := range fields {
				attrs[path+a.Name], _ = a.ReadValue()
			}
		}
	})
	if grid == nil || attrs["/what/object"] != "COMP" || attrs["/dataset1/data1/quantity"] != "DBZH" ||
		attrs["/where/projdef"] != dmiProjection || attrs["/where/UL_lat"] != 60.0 || attrs["/where/UL_lon"] != 3.0 ||
		attrs["/where/xscale"] != int64(500) || attrs["/where/yscale"] != int64(500) ||
		attrs["/what/nodata"] != int64(255) || attrs["/what/undetect"] != 0.0 {
		return nil
	}
	// The file records seconds; the index labels the nominal scan minute.
	date, _ := attrs["/what/date"].(string)
	clock, _ := attrs["/what/time"].(string)
	stamp, err := time.Parse("20060102150405", date+clock)
	if err != nil || !stamp.Truncate(time.Minute).Equal(observed.Truncate(time.Minute)) {
		return nil
	}
	shape, err := grid.Shape()
	if err != nil || len(shape) != 2 || shape[0] != dmiHeight || shape[1] != dmiWidth {
		return nil
	}
	typ, err := grid.Datatype()
	if err != nil || typ.Class != hdf5.ClassInteger || typ.Signed || typ.Size != 1 {
		return nil
	}
	gain, _ := attrs["/what/gain"].(float64)
	offset, ok := attrs["/what/offset"].(float64)
	a, _ := attrs["/how/zr-a"].(float64)
	b, _ := attrs["/how/zr-b"].(float64)
	if !ok || !(gain > 0 && a > 0 && b > 0) {
		return nil
	}
	values, err := grid.Read()
	if err != nil || len(values) != dmiWidth*dmiHeight {
		return nil
	}
	return projectRadar(values, radarLevels(gain, offset, a, b))
}

// Palette index 0 is dry, 1–6 are increasing rain rates and 7 is the
// translucent line used to distinguish missing coverage from dry weather.
var radarColors = color.Palette{
	color.Transparent,
	color.RGBA{145, 228, 255, 255}, color.RGBA{94, 215, 255, 255},
	color.RGBA{0, 170, 255, 255}, color.RGBA{0, 128, 255, 255},
	color.RGBA{0, 85, 255, 255}, color.RGBA{122, 0, 135, 255},
	color.NRGBA{18, 30, 45, 80},
}

func radarLevels(gain, offset, a, b float64) [256]byte {
	// Convert the file's dBZ calibration and Z = a * R^b relation to
	// estimated mm/h once for each possible reflectivity code.
	var levels [256]byte
	for code := 1; code < 255; code++ {
		dbz := float64(code)*gain + offset
		rate := math.Pow(math.Pow(10, dbz/10)/a, 1/b)
		for _, minimum := range [...]float64{0.03, 0.05, 0.2, 1, 5, 15} {
			if rate >= minimum {
				levels[code]++
			}
		}
	}
	return levels
}

// WGS84 oblique stereographic projection (+proj=stere). Factor the angular
// terms by row and column so the pixel loop needs no trigonometric calls.
type radarAngle struct{ sin, cos float64 }

const (
	dmiEccentricity = 0.08181919084262149
	radians         = math.Pi / 180
)

func radarLongitude(lon float64) radarAngle {
	s, c := math.Sincos((lon - 10.5666) * radians)
	return radarAngle{s, c}
}

func radarLatitude(lat float64) radarAngle {
	// Convert geodetic to conformal latitude.
	s := math.Sin(lat * radians)
	psi := math.Atanh(s) - dmiEccentricity*math.Atanh(dmiEccentricity*s)
	return radarAngle{math.Tanh(psi), 1 / math.Cosh(psi)}
}

var (
	dmiCenter = radarLatitude(56)
	dmiScale  = 2 * 6378137 * math.Cos(56*radians) /
		(dmiCenter.cos * math.Sqrt(1-math.Pow(dmiEccentricity*math.Sin(56*radians), 2)))
	dmiWest, dmiNorth = radarMeters(radarLatitude(60), radarLongitude(3))
)

func radarMeters(lat, lon radarAngle) (float64, float64) {
	k := dmiScale / (1 + dmiCenter.sin*lat.sin + dmiCenter.cos*lat.cos*lon.cos)
	return k * lat.cos * lon.sin, k * (dmiCenter.cos*lat.sin - dmiCenter.sin*lat.cos*lon.cos)
}

func projectRadar(values []float64, levels [256]byte) []byte {
	// Inverse-map each Web Mercator pixel to the nearest DMI sample.
	// Keep the same zoom-6 extent as drawMap, at 3x resolution (~450 m).
	const tile = 3 * 256
	const world = 64 * tile
	img := image.NewPaletted(image.Rect(0, 0, 4*tile, 2*tile), radarColors)
	var columns [4 * tile]radarAngle
	for x := range columns {
		columns[x] = radarLongitude((32*tile+float64(x)+0.5)*360/world - 180)
	}
	for y := range img.Rect.Dy() {
		mercatorY := math.Pi * (1 - 2*(19*tile+float64(y)+0.5)/world)
		lat := radarLatitude(math.Atan(math.Sinh(mercatorY)) / radians)
		row := img.Pix[y*img.Stride:]
		for x, lon := range columns {
			east, north := radarMeters(lat, lon)
			col := int(math.Round((east - dmiWest) / 500))
			line := int(math.Round((dmiNorth - north) / 500))
			code := byte(255)
			if col >= 0 && col < dmiWidth && line >= 0 && line < dmiHeight {
				code = byte(values[line*dmiWidth+col])
			}
			if code == 255 && (x+y)%24 < 3 {
				row[x] = 7
			} else {
				row[x] = levels[code]
			}
		}
	}
	var buf bytes.Buffer
	if png.Encode(&buf, img) != nil {
		return nil
	}
	return buf.Bytes()
}
