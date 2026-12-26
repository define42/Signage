package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func postHeartbeat(i *inventory, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/heartbeat?device=ffffffffffffffff", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	(&server{inventory: i}).ServeHTTP(w, r)
	return w
}

func getInventory(i *inventory, auth string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/devices?token=test-token", nil)
	if auth != "" {
		r.Header.Set("Authorization", auth)
	}
	(&server{inventory: i}).ServeHTTP(w, r)
	return w
}

func TestDisabledInventory(t *testing.T) {
	i := newInventory("", map[string]deviceConfig{"1000000000000001": {Name: "Lobby"}})
	if i != nil {
		t.Fatal("allocated inventory without a token")
	}
	if w := postHeartbeat(i, ""); w.Code != 204 || w.Body.Len() != 0 {
		t.Errorf("disabled heartbeat returned %d %q", w.Code, w.Body)
	}
	if w := getInventory(i, "Bearer test-token"); w.Code != 404 {
		t.Errorf("disabled list returned %d", w.Code)
	}
}

func TestInventoryAuthorizationAndMethods(t *testing.T) {
	i := newInventory("test-token", nil)
	for _, auth := range []string{"", "test-token", "Basic test-token", "Bearer TEST-TOKEN", "Bearer ffffffffffffffff"} {
		w := getInventory(i, auth)
		if w.Code != 401 || w.Header().Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("auth %q returned %d %v", auth, w.Code, w.Header())
		}
	}
	w := httptest.NewRecorder()
	i.list(w, httptest.NewRequest("POST", "/api/devices", nil))
	if w.Code != 405 || w.Header().Get("Allow") != "GET" {
		t.Errorf("POST list returned %d %v", w.Code, w.Header())
	}
	w = httptest.NewRecorder()
	i.heartbeat(w, httptest.NewRequest("GET", "/api/heartbeat", nil))
	if w.Code != 405 || w.Header().Get("Allow") != "POST" {
		t.Errorf("GET heartbeat returned %d %v", w.Code, w.Header())
	}
}

func TestMalformedHeartbeat(t *testing.T) {
	i := newInventory("test-token", nil)
	const valid = "device=0000000012345678"
	for _, body := range []string{"", "device=", "device=0000000000000000", "device=1234",
		"device=111111111111111g", "device=%zz", valid + "&" + valid, valid + "&name=Admin"} {
		if w := postHeartbeat(i, body); w.Code != 400 {
			t.Errorf("body %q returned %d", body, w.Code)
		}
	}
	if w := postHeartbeat(i, strings.Repeat("x", 129)); w.Code != 413 {
		t.Errorf("oversized heartbeat returned %d", w.Code)
	}
	w := httptest.NewRecorder()
	i.heartbeat(w, httptest.NewRequest("POST", "/api/heartbeat", strings.NewReader(valid)))
	if w.Code != 415 {
		t.Errorf("missing content type returned %d", w.Code)
	}
	if w := getInventory(i, "Bearer test-token"); w.Code != 200 || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Errorf("expected empty array, got %d %q", w.Code, w.Body)
	}
}

func TestInventoryTimestamps(t *testing.T) {
	i := newInventory("test-token", map[string]deviceConfig{
		"0000000000000001": {Name: "Lobby"},
		"0000000000000003": {Name: "Kitchen"},
	})
	now := time.Date(2026, 6, 1, 10, 0, 0, 0, time.FixedZone("CEST", 2*3600))
	i.now = func() time.Time { return now }
	beat := func(id string) {
		t.Helper()
		if w := postHeartbeat(i, "device="+id); w.Code != 204 || w.Body.Len() != 0 {
			t.Fatalf("heartbeat returned %d %q", w.Code, w.Body)
		}
	}
	beat("0000000000000001")
	beat("000000000000000A")
	now = now.Add(89 * time.Second)
	beat("0000000000000001")
	now = now.Add(2 * time.Second)
	w := getInventory(i, "Bearer test-token")
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("inventory returned %d %v", w.Code, w.Header())
	}
	var rows []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	want := []map[string]any{
		{"device": "0000000000000001", "name": "Lobby", "last_seen": "2026-06-01T08:01:29Z", "online": true},
		{"device": "0000000000000003", "name": "Kitchen", "last_seen": nil, "online": false},
		{"device": "000000000000000a", "name": "", "last_seen": "2026-06-01T08:00:00Z", "online": false},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("unexpected inventory %s", w.Body)
	}
}

func TestInventoryDiscoveryLimit(t *testing.T) {
	const known = "ffffffffffffffff"
	i := newInventory("test-token", map[string]deviceConfig{known: {}})
	now := time.Unix(1, 0)
	i.now = func() time.Time { return now }
	for n := 1; n <= maxDiscovered; n++ {
		i.record(fmt.Sprintf("%016x", n))
		now = now.Add(time.Second)
	}
	i.record("0000000000000001")
	i.record(fmt.Sprintf("%016x", maxDiscovered+1))
	if len(i.devices) != maxDiscovered+1 || i.devices[known] == nil ||
		i.devices["0000000000000001"] == nil || i.devices["0000000000000002"] != nil {
		t.Error("expected eviction of the oldest unconfigured device")
	}
}
