package main

import (
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"
)

// Spread the readings across Denmark. Use the actual observation coordinates
// from DMI, including for the harbour gauges that measure water temperature.
var temperatureStations = []struct{ id, kind, name string }{
	{"06030", "air", "Aalborg"},
	{"22333", "water", "Aarhus Havn"},
	{"06186", "air", "Frederiksberg"},
	{"25151", "water", "Esbjerg Havn"},
	{"06120", "air", "Odense Lufthavn"},
	{"20043", "water", "Hirtshals Havn"},
	{"06190", "air", "Bornholms Lufthavn"},
	{"31623", "water", "Gedser Havn"},
	{"06060", "air", "Karup"},
	{"30334", "water", "Københavns Havn"},
	{"06104", "air", "Billund Lufthavn"},
	{"21011", "water", "Hanstholm Havn"},
	{"06058", "air", "Hvide Sande"},
	{"29394", "water", "Korsør Havn"},
	{"06118", "air", "Sønderborg Lufthavn"},
	{"22122", "water", "Grenå Havn"},
	{"06141", "air", "Abed"},
	{"30015", "water", "Hornbæk Havn"},
	{"06041", "air", "Skagen Fyr"},
	{"23289", "water", "Fredericia Havn"},
}

type temperature struct {
	Kind     string    `json:"kind"`
	Name     string    `json:"name"`
	Lat      float64   `json:"lat"`
	Lon      float64   `json:"lon"`
	Celsius  float64   `json:"celsius"`
	Observed time.Time `json:"observed"`
}

type temperatureCache struct {
	mu        sync.Mutex
	transport http.RoundTripper
	next      time.Time
	readings  map[string]temperature
}

func (c *temperatureCache) serve(w http.ResponseWriter) {
	data := c.lookup()
	if len(data) == 0 {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	json.NewEncoder(w).Encode(data)
}

// DMI reports every ten minutes. Share one refresh across displays and
// let each station expire independently if one feed or gauge goes offline.
func (c *temperatureCache) lookup() []temperature {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if !now.Before(c.next) {
		c.next = now.Add(10 * time.Minute)
		var air, water map[string]temperature
		var wg sync.WaitGroup
		wg.Go(func() { air = c.fetch("metObs", "temp_dry", now) })
		wg.Go(func() { water = c.fetch("oceanObs", "tw", now) })
		wg.Wait()
		if c.readings == nil {
			c.readings = make(map[string]temperature)
		}
		for _, station := range temperatureStations {
			feed := air
			if station.kind == "water" {
				feed = water
			}
			if t := feed[station.id]; t.Observed.After(c.readings[station.id].Observed) {
				t.Kind, t.Name = station.kind, station.name
				c.readings[station.id] = t
			}
		}
	}
	data := make([]temperature, 0, len(c.readings))
	for _, station := range temperatureStations {
		t := c.readings[station.id]
		if now.Sub(t.Observed) <= 45*time.Minute {
			data = append(data, t)
		}
	}
	return data
}

func (c *temperatureCache) fetch(collection, parameter string, now time.Time) map[string]temperature {
	client := http.Client{
		Transport: c.transport,
		Timeout:   5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	res, err := client.Get("https://opendataapi.dmi.dk/v2/" + collection +
		"/collections/observation/items?parameterId=" + parameter + "&period=latest-hour&bbox=7,54,16,58")
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil
	}
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit {
		return nil
	}
	var feed struct {
		Type     string
		Features []struct {
			Geometry struct {
				Type        string
				Coordinates []float64
			}
			Properties struct {
				StationID, ParameterID, Observed string
				Value                            *float64
			}
		}
	}
	if json.Unmarshal(data, &feed) != nil || feed.Type != "FeatureCollection" {
		return nil
	}
	latest := make(map[string]temperature)
	for _, f := range feed.Features {
		p, xy := f.Properties, f.Geometry.Coordinates
		if p.ParameterID != parameter || p.StationID == "" || p.Value == nil ||
			*p.Value < -50 || *p.Value > 50 || f.Geometry.Type != "Point" ||
			len(xy) < 2 || xy[0] < 7 || xy[0] > 16 || xy[1] < 54 || xy[1] > 58 {
			continue
		}
		observed, err := time.Parse(time.RFC3339, p.Observed)
		if err != nil || observed.After(now.Add(time.Minute)) || !observed.After(latest[p.StationID].Observed) {
			continue
		}
		latest[p.StationID] = temperature{Lat: xy[1], Lon: xy[0], Celsius: *p.Value, Observed: observed}
	}
	return latest
}
