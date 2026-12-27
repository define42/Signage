package main

import (
	"math"
	"os"
	"strings"
	"time"

	"github.com/scigolib/hdf5"
)

// A full-range sweep has 360 clockwise rays starting at true north.
// Keep only the calibrated color indices, with 255 reserved for no data.
type radarSweep struct {
	lat, lon, elevation float64
	bins                int
	levels              []byte
}

func readRadarSweep(data []byte, node string, observed time.Time) *radarSweep {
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
	file.SetReadLimit(4 << 20)
	// ODIM stores one dataset group per elevation. Select by angle and
	// reject high sweeps even when the normal half-degree sweep is absent.
	var scan string
	angle := 0.6
	groups := make(map[string]*hdf5.Group)
	grids := make(map[string]*hdf5.Dataset)
	file.Walk(func(path string, obj hdf5.Object) {
		switch v := obj.(type) {
		case *hdf5.Group:
			groups[path] = v
			if strings.HasPrefix(path, "/dataset") && strings.HasSuffix(path, "/where/") {
				el, ok := radarAttrs(v)["elangle"].(float64)
				if ok && el >= 0 && el < angle {
					angle, scan = el, strings.TrimSuffix(path, "where/")
				}
			}
		case *hdf5.Dataset:
			grids[path] = v
		}
	})
	what := radarAttrs(groups["/what/"])
	source, _ := what["source"].(string)
	if scan == "" || what["object"] != "PVOL" || !strings.Contains(","+source+",", ",NOD:"+node+",") ||
		what["date"] != observed.Format("20060102") || what["time"] != observed.Format("150405") {
		return nil
	}
	where := radarAttrs(groups["/where/"])
	lat, _ := where["lat"].(float64)
	lon, _ := where["lon"].(float64)
	geometry := radarAttrs(groups[scan+"where/"])
	bins, _ := geometry["nbins"].(int64)
	if !(lat >= 54 && lat <= 59 && lon >= 7 && lon <= 16) || bins < 470 || bins > 480 ||
		geometry["nrays"] != int64(360) || geometry["a1gate"] != int64(0) ||
		geometry["rstart"] != 0.5 || geometry["rscale"] != 500.0 {
		return nil
	}
	// DMI data1 is clutter-filtered horizontal reflectivity, unlike TH.
	grid := grids[scan+"data1/data"]
	meta := radarAttrs(groups[scan+"data1/what/"])
	gain, _ := meta["gain"].(float64)
	offset, ok := meta["offset"].(float64)
	if grid == nil || meta["quantity"] != "DBZH" || meta["nodata"] != 255.0 || meta["undetect"] != 0.0 ||
		!ok || !(gain > 0) || math.IsInf(gain, 0) || math.IsNaN(offset) || math.IsInf(offset, 0) {
		return nil
	}
	shape, err := grid.Shape()
	if err != nil || len(shape) != 2 || shape[0] != 360 || shape[1] != uint64(bins) {
		return nil
	}
	typ, err := grid.Datatype()
	if err != nil || typ.Class != hdf5.ClassInteger || typ.Signed || typ.Size != 1 {
		return nil
	}
	values, err := grid.Read()
	if err != nil || len(values) != 360*int(bins) {
		return nil
	}
	levels := make([]byte, len(values))
	colors := radarLevels(gain, offset)
	for i, value := range values {
		levels[i] = colors[byte(value)]
	}
	return &radarSweep{lat: lat, lon: lon, elevation: angle, bins: int(bins), levels: levels}
}

func radarAttrs(group *hdf5.Group) map[string]any {
	if group == nil {
		return nil
	}
	fields, err := group.Attributes()
	if err != nil {
		return nil
	}
	values := make(map[string]any, len(fields))
	for _, f := range fields {
		values[f.Name], _ = f.ReadValue()
	}
	return values
}

func radarLevels(gain, offset float64) [256]byte {
	// Volume scans supply the dBZ calibration. Use the same Marshall-Palmer
	// relation as DMI's composite (Z = 200 R^1.6) to estimate mm/h.
	var levels [256]byte
	levels[255] = 255
	for code := 1; code < 255; code++ {
		dbz := float64(code)*gain + offset
		rate := math.Pow(math.Pow(10, dbz/10)/200, 1/1.6)
		for _, minimum := range [...]float64{0.03, 0.05, 0.2, 1, 5, 15} {
			if rate >= minimum {
				levels[code]++
			}
		}
	}
	return levels
}
