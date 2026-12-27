package main

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const aircraftURL = "https://api.adsb.lol/v2/point/56.15/11.4/250"

var icaoID = regexp.MustCompile(`^[0-9a-fA-F]{6}$`)

type aircraft struct {
	Role      string   `json:"role"`
	IconScale float64  `json:"iconScale"`
	Hex       string   `json:"hex"`
	Flight    string   `json:"flight,omitempty"`
	Lat       float64  `json:"lat"`
	Lon       float64  `json:"lon"`
	Track     *float64 `json:"track,omitempty"`
	Altitude  int      `json:"altitude"`        // metres
	Speed     *int     `json:"speed,omitempty"` // km/t
}

type aircraftCache struct {
	mu        sync.Mutex
	transport http.RoundTripper
	next      time.Time
	updated   time.Time
	planes    []aircraft
}

func (c *aircraftCache) serve(w http.ResponseWriter) {
	planes, updated := c.lookup()
	w.Header().Set("Content-Type", "application/json")
	if planes == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		planes = []aircraft{}
	} else {
		w.Header().Set("Last-Modified", updated.UTC().Format(http.TimeFormat))
	}
	json.NewEncoder(w).Encode(planes)
}

// One bounded lookup serves simultaneous starts. Even on errors, three minutes
// between attempts keeps a single server below the 500/day keyless quota.
func (c *aircraftCache) lookup() ([]aircraft, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if now.Before(c.next) {
		return c.planes, c.updated
	}
	c.next = now.Add(3 * time.Minute)
	c.planes = nil
	client := http.Client{
		Transport: c.transport,
		Timeout:   3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	res, err := client.Get(aircraftURL)
	if err != nil {
		return nil, time.Time{}
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests {
		value := res.Header.Get("Retry-After")
		until, _ := http.ParseTime(value)
		if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
			until = time.Now().Add(time.Duration(seconds) * time.Second)
		}
		if until.After(c.next) {
			c.next = until
		}
	}
	if res.StatusCode != http.StatusOK {
		return nil, time.Time{}
	}
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit {
		return nil, time.Time{}
	}
	c.planes = nearbyAircraft(data)
	c.updated = now
	return c.planes, c.updated
}

func nearbyAircraft(data []byte) []aircraft {
	var response struct {
		Aircraft []struct {
			Hex, Flight, Category string
			DBFlags               uint   `json:"dbFlags"`
			ICAOType              string `json:"t"`
			Lat, Lon              float64
			Track                 *float64
			Speed                 *float64        `json:"gs"`
			Seen                  *float64        `json:"seen_pos"`
			Altitude              json.RawMessage `json:"alt_baro"`
		} `json:"ac"`
	}
	if json.Unmarshal(data, &response) != nil || response.Aircraft == nil {
		return nil
	}
	index := make(map[string]int)
	planes := make([]aircraft, 0, len(response.Aircraft))
	for _, a := range response.Aircraft {
		// alt_baro is the string "ground" for surface traffic.
		alt, err := strconv.ParseFloat(string(a.Altitude), 64)
		if err != nil || alt <= 0 || !icaoID.MatchString(a.Hex) ||
			a.Seen == nil || *a.Seen < 0 || *a.Seen > 60 ||
			a.Lat < 54.10 || a.Lat > 58.12 || a.Lon < 4.9 || a.Lon > 17.90 {
			continue
		}
		plane := aircraft{
			Role:      aircraftRole(a.ICAOType, a.Category, a.Flight, a.DBFlags),
			IconScale: aircraftIconScale(a.ICAOType, a.Category),
			Hex:       strings.ToLower(a.Hex), Flight: strings.TrimSpace(a.Flight),
			Lat: a.Lat, Lon: a.Lon, Track: a.Track,
			Altitude: int(math.Round(alt * 0.3048)),
		}
		if a.Speed != nil && *a.Speed >= 0 {
			plane.Speed = new(int(math.Round(*a.Speed * 1.852)))
		}
		if i, ok := index[plane.Hex]; ok {
			if plane.distance() < planes[i].distance() {
				planes[i] = plane
			}
		} else {
			index[plane.Hex] = len(planes)
			planes = append(planes, plane)
		}
	}
	return planes
}

func (a aircraft) distance() float64 {
	return math.Hypot(a.Lat-56.15, (a.Lon-11.4)*math.Cos(56.15*math.Pi/180))
}
