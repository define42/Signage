package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeviceConfig(t *testing.T) {
	for _, raw := range []string{
		`null`, `[]`, `{}{}`, `{broken`, `{"deadbeef":{}}`, `{"0000000000000000":{}}`,
		`{"123456789012345z":{}}`, `{"1234567890123456":{"screen1":1}}`,
		`{"000000000000000a":{},"000000000000000A":{}}`, `{"1234567890123456":{"scren1":"Hello"}}`,
	} {
		if _, err := parseDevices(raw); err == nil {
			t.Errorf("accepted invalid device config %s", raw)
		}
	}
	for _, raw := range []string{"", "{}"} {
		if devices, err := parseDevices(raw); err != nil || len(devices) != 0 {
			t.Errorf("empty configuration %q returned %v %v", raw, devices, err)
		}
	}
}

func TestIdentifiedScreens(t *testing.T) {
	const id = "0123456789abcdef"
	s := testServer(t)
	var err error
	s.devices, err = parseDevices(`{"0123456789ABCDEF":{"name":"Inventory label","screen1":"Hello <b>Pi</b>","screen2":"Schedule"}}`)
	if err != nil {
		t.Fatal(err)
	}
	for route, want := range map[string]string{
		"/screen/1/?device=" + id:           "Hello &lt;b&gt;Pi&lt;/b&gt;",
		"/screen1?x=3&device=" + id:         "Hello &lt;b&gt;Pi&lt;/b&gt;",
		"/screen/2/index.html?device=" + id: "Schedule",
		"/screen2?device=0123456789ABCDEF":  "Schedule",
	} {
		w := request(s, http.MethodGet, route)
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, "Pi "+id) || !strings.Contains(body, "<h1>"+want+"</h1>") ||
			strings.Contains(body, "Inventory label") || w.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("unexpected response for %q: %d %q", route, w.Code, body)
		}
	}
	for _, query := range []string{"", "?", "?device=0000000000000000", "?device=<bad>", "?device=" + id + "&device=" + id} {
		body := request(s, http.MethodGet, "/screen1"+query).Body.String()
		if !strings.Contains(body, "<h1>Screen 1</h1>") || strings.Contains(body, "<span>Pi ") {
			t.Errorf("unexpected personalization for %q", query)
		}
	}
	body := request(s, http.MethodGet, "/screen1?device=1111111111111111").Body.String()
	if !strings.Contains(body, "Pi 1111111111111111") || !strings.Contains(body, "<h1>Screen 1</h1>") {
		t.Error("unconfigured serial should identify the Pi and keep default content")
	}
	if got := request(s, "GET", "/?a=b&device="+id).Header().Get("Location"); got != "/screen/1/?a=b&device="+id {
		t.Errorf("root redirect lost query: %q", got)
	}
}

func TestDeviceOverridePrecedence(t *testing.T) {
	s := testServer(t)
	const id = "0123456789abcdef"
	for name, content := range map[string]string{
		"devices/" + id + "/screen/1/index.html":      "assigned",
		"screen/1/index.html":                         "shared",
		"devices/" + id + "/announcements/index.html": "custom",
		"devices/" + id + "/pi5/boot.img":             "invalid",
	} {
		dest := filepath.Join(s.site.Name(), name)
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for route, want := range map[string]string{
		"/screen1?device=" + id:            "assigned",
		"/screen/1/?device=" + id:          "assigned",
		"/announcements/?device=" + id:     "custom",
		"/screen1?device=aaaaaaaaaaaaaaaa": "shared",
		"/screen1":                         "shared",
	} {
		if body := request(s, "GET", route).Body.String(); body != want {
			t.Errorf("%s returned %q", route, body)
		}
	}
	if w := request(s, "GET", "/pi5/boot.img?device="+id); w.Code != 404 {
		t.Error("device ID affected boot lookup")
	}
}
