package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPi4Relay(t *testing.T) {
	for _, raw := range []string{"http://host", "https:///pi4", "https://user@host", "https://host/path", "https://host?key=value", "https://host#tag"} {
		if _, err := newPi4Relay(raw); err == nil {
			t.Errorf("accepted origin %q", raw)
		}
	}
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" ||
			r.Header.Get("Accept-Encoding") != "identity" {
			t.Error("unexpected client data or compression at origin")
		}
		switch r.URL.Path {
		case "/pi4/boot.img", "/pi4/boot.sig":
			w.Header().Set("Content-Length", "4")
			w.Write([]byte("boot"))
		default:
			t.Error("unexpected origin path")
		}
	}))
	defer origin.Close()
	s := testServer(t)
	var err error
	s.relay, err = newPi4Relay(origin.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	s.relay.client.Transport = origin.Client().Transport
	for _, path := range []string{"/pi4/boot.img", "/pi4/boot.sig"} {
		req := httptest.NewRequest("GET", path+"?test=1", nil)
		req.Header.Set("Cookie", "test=1")
		req.Header.Set("Authorization", "Bearer test")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != 200 || w.Body.String() != "boot" || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s returned %d %q", path, w.Code, w.Body)
		}
		w = request(s, "HEAD", path)
		if w.Code != 200 || w.Body.Len() != 0 || w.Header().Get("Content-Length") != "4" {
			t.Errorf("invalid HEAD %s", path)
		}
	}
	for path, status := range map[string]int{
		"/healthz": 200, "/pi5/boot.img": 404, "/pi4/system-1234567890abcdef.squashfs": 404,
		"/pi4/../pi4/boot.img": 404, "/screen1": 404,
	} {
		if w := request(s, "GET", path); w.Code != status {
			t.Errorf("GET %s returned %d", path, w.Code)
		}
	}
	if w := request(s, "POST", "/pi4/boot.img"); w.Code != http.StatusMethodNotAllowed {
		t.Error("unexpected relay method")
	}
}

func TestPi4RelayRejectsInvalidResponses(t *testing.T) {
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pi4/boot.img":
			http.Redirect(w, r, "/redirect", http.StatusFound)
		case "/pi4/boot.sig":
			w.Header().Set("Content-Length", "4097")
			w.WriteHeader(200)
		default:
			t.Error("relay followed redirect")
		}
	}))
	defer origin.Close()
	s := testServer(t)
	var err error
	s.relay, err = newPi4Relay(origin.URL)
	if err != nil {
		t.Fatal(err)
	}
	s.relay.client.Transport = origin.Client().Transport
	for _, path := range []string{"/pi4/boot.img", "/pi4/boot.sig"} {
		if w := request(s, "GET", path); w.Code != 502 {
			t.Errorf("%s returned %d", path, w.Code)
		}
	}
}
