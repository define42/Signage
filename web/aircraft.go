package main

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const aircraftURL = "https://api.adsb.lol/v2/point/56.15/11.4/250"

var icaoID = regexp.MustCompile(`^[0-9a-fA-F]{6}$`)

type aircraftCache struct {
	mu        sync.Mutex
	transport http.RoundTripper
	next      time.Time
	ids       []string
}

func (c *aircraftCache) serve(w http.ResponseWriter) {
	ids := c.lookup()
	if ids == nil {
		ids = []string{}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ids)
}

// One bounded lookup serves simultaneous starts. Even on errors, four minutes
// between attempts keeps a single server below the 500/day keyless quota.
func (c *aircraftCache) lookup() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if now.Before(c.next) {
		return c.ids
	}
	c.next = now.Add(4 * time.Minute)
	c.ids = nil
	client := http.Client{
		Transport: c.transport,
		Timeout:   3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	res, err := client.Get(aircraftURL)
	if err != nil {
		return nil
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
		return nil
	}
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit {
		return nil
	}
	c.ids = nearbyAircraft(data)
	return c.ids
}

func nearbyAircraft(data []byte) []string {
	var response struct {
		Aircraft []struct {
			Hex      string
			Lat, Lon float64
			Seen     *float64        `json:"seen_pos"`
			Altitude json.RawMessage `json:"alt_baro"`
		} `json:"ac"`
	}
	if json.Unmarshal(data, &response) != nil {
		return nil
	}
	distance := make(map[string]float64)
	var ids []string
	for _, a := range response.Aircraft {
		// alt_baro is the string "ground" for surface traffic.
		alt, err := strconv.ParseFloat(string(a.Altitude), 64)
		if err != nil || alt <= 0 || !icaoID.MatchString(a.Hex) ||
			a.Seen == nil || *a.Seen < 0 || *a.Seen > 60 ||
			a.Lat < 54.10 || a.Lat > 58.12 || a.Lon < 4.9 || a.Lon > 17.90 {
			continue
		}
		id := strings.ToLower(a.Hex)
		d := math.Hypot(a.Lat-56.15, (a.Lon-11.4)*math.Cos(56.15*math.Pi/180))
		if prev, exists := distance[id]; !exists {
			ids = append(ids, id)
		} else if prev <= d {
			continue
		}
		distance[id] = d
	}
	sort.SliceStable(ids, func(i, j int) bool { return distance[ids[i]] < distance[ids[j]] })
	// The map downloads individual traces. Bound the work on a busy day.
	return ids[:min(len(ids), 48)]
}
