package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func testServer(t *testing.T) *server {
	openRoot := func() *os.Root {
		t.Helper()
		root, err := os.OpenRoot(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { root.Close() })
		return root
	}
	return &server{site: openRoot(), boot: openRoot(), mount: "clockwise"}
}

func request(s *server, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, path, nil)
	r.Host = "display.example.org:8080"
	s.ServeHTTP(w, r)
	return w
}

func TestRenderedScreens(t *testing.T) {
	s := testServer(t)
	screens := map[int][]string{
		1: {
			"<h1>CVE briefing</h1>", "CVE / CVSS", `data-mount="clockwise"`,
			`href="/screen/briefing.css"`, `src="/screen/briefing.js"`,
		},
		2: {
			`aria-label="Flights and ships around Denmark"`, `id="map"`, `id="vessels"`, `id="aircraft"`,
			`aria-label="Vessel types"`, `id="vessel-status"`, `Open Waters AIS`,
			`id="temperatures"`, `id="air-time"`, `id="water-time"`, "Harbour water", "DMI", "CC BY 4.0",
			`id="radar"`, `id="radar-opacity" type="range"`, "Rain radar", "Temperatures and radar adapted from",
			`class="legend"`, `data-role="passenger"`, `data-role="cargo"`, `data-role="military"`,
			`data-role="private"`, `data-role="helicopter"`, `data-role="unknown"`,
			`href="/screen/screen.css"`, `src="/screen/briefing.js"`, `src="/screen/screen.js"`,
		},
	}
	for number, expected := range screens {
		for _, route := range []string{"/screen%d", "/screen%d/", "/screen/%d/", "/screen/%d", "/screen/%d/index.html"} {
			path := fmt.Sprintf(route, number)
			w := request(s, http.MethodGet, path)
			if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
				t.Fatalf("GET %s: %d %v", path, w.Code, w.Header())
			}
			body := w.Body.String()
			if number == 1 && strings.Contains(body, "adsb.lol") {
				t.Errorf("GET %s included flights on the CVE screen", path)
			}
			if number == 2 && (strings.Contains(body, "<iframe") || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-src 'none'")) {
				t.Errorf("GET %s must render aircraft without the external map frame", path)
			}
			if number == 2 {
				if strings.Count(body, `id="map"`) != 1 || strings.Count(body, `class="label"`) != 1 ||
					!strings.Contains(w.Header().Get("Content-Security-Policy"), "blob:") {
					t.Errorf("GET %s must share one map with labels only for aircraft", path)
				}
				_, after, _ := strings.Cut(body, `<div class="label">`)
				label, _, _ := strings.Cut(after, "</div>")
				for _, field := range []string{"<strong>", `class="route"`, "<small>"} {
					if !strings.Contains(label, field) {
						t.Errorf("GET %s missing %s inside the aircraft label", path, field)
					}
				}
			}
			if number == 2 && strings.Contains(body, "data-mount") {
				t.Errorf("GET %s rotated screen 2", path)
			}
			for _, text := range expected {
				if !strings.Contains(body, text) {
					t.Errorf("GET %s missing %q", path, text)
				}
			}
			head := request(s, http.MethodHead, path)
			if head.Code != http.StatusOK || head.Body.Len() != 0 || head.Header().Get("Content-Length") != fmt.Sprint(w.Body.Len()) {
				t.Errorf("HEAD %s: %d %v", path, head.Code, head.Header())
			}
		}
	}
}

func TestScreenMount(t *testing.T) {
	s := testServer(t)
	if _, err := screenMount("sideways"); err == nil {
		t.Error("invalid screen mount accepted")
	}
	for value, want := range map[string]string{
		"": "clockwise", "clockwise": "clockwise", "counterclockwise": "counterclockwise", "none": "none",
	} {
		mount, err := screenMount(value)
		if err != nil || mount != want {
			t.Fatalf("screenMount(%q) = %q, %v", value, mount, err)
		}
		s.mount = mount
		if body := request(s, "GET", "/screen/1/").Body.String(); !strings.Contains(body, `data-mount="`+want+`"`) {
			t.Errorf("mount %q not reflected in CVE page", want)
		}
		if body := request(s, "GET", "/screen1?mount=none").Body.String(); !strings.Contains(body, `data-mount="none"`) {
			t.Error("preview should be upright")
		}
	}
}

func TestSiteOverrides(t *testing.T) {
	s := testServer(t)
	if got := request(s, "GET", "/").Header().Get("Location"); got != "/screen/1/" {
		t.Errorf("default homepage points at %q", got)
	}
	for _, dir := range []string{"screen", "screen/1", "custom"} {
		if err := s.site.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"index.html", "screen/1/index.html", "custom/index.html"} {
		if err := os.WriteFile(s.site.Name()+"/"+name, []byte(name), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]string{
		"/": "index.html", "/screen/1/": "screen/1/index.html", "/screen1": "screen/1/index.html", "/custom/": "custom/index.html",
	} {
		if got := request(s, "GET", path).Body.String(); got != want {
			t.Errorf("%s returned %q, want %q", path, got, want)
		}
	}
	if !strings.Contains(request(s, "GET", "/screen2").Body.String(), "Flights and ships around Denmark") {
		t.Error("overriding screen one changed screen two")
	}
}

func TestBootDelivery(t *testing.T) {
	s := testServer(t)
	for _, name := range []string{"boot.img", "boot.sig", "system-0123456789abcdef.squashfs"} {
		if err := os.WriteFile(s.boot.Name()+"/"+name, []byte("0123456789"), 0644); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("GET", "/pi5/"+name, nil)
		r.Header.Set("Range", "bytes=3-5")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != http.StatusPartialContent || w.Body.String() != "345" || w.Header().Get("Content-Range") != "bytes 3-5/10" {
			t.Errorf("%s returned %d %v %q", name, w.Code, w.Header(), w.Body)
		}
		head := request(s, "HEAD", "/pi5/"+name)
		if head.Code != 200 || head.Header().Get("Content-Length") != "10" || head.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s HEAD returned %d %v", name, head.Code, head.Header())
		}
	}
}

func TestPrebuiltPi4Delivery(t *testing.T) {
	s := testServer(t)
	if err := s.boot.Mkdir("pi4", 0755); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"boot.img", "boot.sig", "system-0123456789abcdef.squashfs"} {
		if err := os.WriteFile(s.boot.Name()+"/"+file, []byte("pi5"), 0644); err != nil {
			t.Fatal(err)
		}
		if w := request(s, "GET", "/pi4/"+file); w.Code != 404 {
			t.Fatalf("Pi 4 path served Pi 5 %s", file)
		}
		if err := os.WriteFile(s.boot.Name()+"/pi4/"+file, []byte("pi4"), 0644); err != nil {
			t.Fatal(err)
		}
		for _, model := range []string{"pi4", "pi5"} {
			w := request(s, "GET", "/"+model+"/"+file)
			if w.Code != 200 || w.Body.String() != model || w.Header().Get("Content-Type") != "application/octet-stream" {
				t.Fatalf("%s %s returned %d %q", model, file, w.Code, w.Body)
			}
		}
	}
}

func TestPi4PathsReservedAndNoSymlinks(t *testing.T) {
	s := testServer(t)
	if err := s.site.Mkdir("pi4", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.site.Name()+"/pi4/index.html", []byte("public override"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.boot.Name()+"/boot.img", []byte("pi5"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(".", s.boot.Name()+"/pi4"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/pi4", "/pi4/", "/pi4/index.html", "/pi4/boot.img", "/pi4/../boot.img", "/pi5/pi4/boot.img"} {
		if w := request(s, "GET", path); w.Code != 404 {
			t.Errorf("%s returned %d %q", path, w.Code, w.Body)
		}
	}
	if err := os.Remove(s.boot.Name() + "/pi4"); err != nil {
		t.Fatal(err)
	}
	if err := s.boot.Mkdir("pi4", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../boot.img", s.boot.Name()+"/pi4/boot.img"); err != nil {
		t.Fatal(err)
	}
	if w := request(s, "GET", "/pi4/boot.img"); w.Code != 404 {
		t.Error("served a symlinked Pi 4 image")
	}
}

func TestAircraftEndpoint(t *testing.T) {
	s := testServer(t)
	var calls int
	s.aircraft.transport = feedTransport(func(r *http.Request) (int, string) {
		calls++
		return http.StatusOK, `{"ac":[{"hex":"A12345","flight":"SAS53  ","t":"C172","dbFlags":1,"lat":56,"lon":11,"seen_pos":1,"alt_baro":25000,"gs":0,"track":0}]}`
	})
	const path = "/screen/aircraft.json"
	request(s, http.MethodGet, "/screen2")
	request(s, http.MethodHead, path)
	if calls != 0 {
		t.Fatal("page version checks and HEAD must not trigger aircraft lookups")
	}
	w := request(s, http.MethodGet, path)
	const want = `[{"role":"military","iconScale":0.65,"hex":"a12345","flight":"SAS53","lat":56,"lon":11,"track":0,"altitude":7620,"speed":0}]`
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" ||
		w.Header().Get("Last-Modified") != s.aircraft.updated.UTC().Format(http.TimeFormat) ||
		w.Header().Get("Content-Type") != "application/json" || strings.TrimSpace(w.Body.String()) != want || calls != 1 {
		t.Fatalf("unexpected aircraft response: %d %v %q, lookups %d", w.Code, w.Header(), w.Body, calls)
	}
}
