package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestFirmwareHTTPBootFiles(t *testing.T) {
	s := testServer(t)
	if err := s.boot.Mkdir("pi4", 0755); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"boot.img", "boot.sig"} {
		if err := os.WriteFile(s.boot.Name()+"/pi4/"+file, []byte(file), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		method, target, byteRange string
		status                    int
		body                      string
	}{
		{"GET", "/pi4/boot.img", "", 200, "boot.img"},
		{"GET", "/pi4/boot.sig?rev=1", "", 200, "boot.sig"},
		{"HEAD", "/pi4/boot.img?rev=2", "", 200, ""},
		{"HEAD", "/pi4/boot.sig", "", 200, ""},
		{"GET", "/pi4/boot.img?path=a%2Fb", "bytes=5-7", 206, "img"},
		{"GET", "/pi4/boot.sig", "bytes=5-7", 206, "sig"},
	} {
		t.Run(tc.method+" "+tc.target+" "+tc.byteRange, func(t *testing.T) {
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.target || r.Header.Get("Range") != tc.byteRange {
					t.Fatal("firmware request changed in transit")
				}
				s.ServeHTTP(w, r)
			})
			r := httptest.NewRequest(tc.method, tc.target, nil)
			if tc.byteRange != "" {
				r.Header.Set("Range", tc.byteRange)
			}
			w := httptest.NewRecorder()
			firmwareHTTP(next, "https://signage.example.org").ServeHTTP(w, r)
			if w.Code != tc.status || w.Body.String() != tc.body || w.Header().Get("Location") != "" {
				t.Fatalf("got %d %v %q", w.Code, w.Header(), w.Body)
			}
			if tc.byteRange != "" && w.Header().Get("Content-Range") != "bytes 5-7/8" {
				t.Errorf("unexpected Content-Range %q", w.Header().Get("Content-Range"))
			}
		})
	}
}

func TestFirmwareHTTPRedirects(t *testing.T) {
	const origin = "https://signage.example.org"
	for _, tc := range []struct{ method, target string }{
		{"GET", "/"},
		{"GET", "/healthz"},
		{"GET", "/screen/1/a%20b?x=1&x=a%2Fb+z"},
		{"GET", "/pi4/system-0123456789abcdef.squashfs"},
		{"GET", "/pi5/boot.img"},
		{"HEAD", "/pi5/boot.sig?rev=2"},
		{"GET", "/pi4/boot.img/"},
		{"GET", "/pi4//boot.sig"},
		{"GET", "/pi4/%62oot.img"},
		{"GET", "/pi4/boot%2Esig?x=1"},
		{"GET", "/pi4%2Fboot.img"},
		{"GET", "//another.example.org/pi4/boot.img"},
		{"POST", "/pi4/boot.img?rev=3"},
		{"OPTIONS", "/pi4/boot.sig"},
	} {
		t.Run(tc.method+" "+tc.target, func(t *testing.T) {
			next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Fatal("unexpected plaintext request passed to the application")
			})
			r := httptest.NewRequest(tc.method, tc.target, nil)
			r.Host = "other.example.org:8080"
			w := httptest.NewRecorder()
			firmwareHTTP(next, origin).ServeHTTP(w, r)
			if w.Code != http.StatusPermanentRedirect || w.Header().Get("Location") != origin+tc.target {
				t.Errorf("got %d redirect to %q, want 308 to %q", w.Code, w.Header().Get("Location"), origin+tc.target)
			}
		})
	}
}

func TestPublicHost(t *testing.T) {
	for _, origin := range []string{"https://signage.example.org", "HTTPS://SIGNAGE.EXAMPLE.ORG/"} {
		if got, err := publicHost(origin); err != nil || got != "signage.example.org" {
			t.Errorf("publicHost(%q) = %q, %v", origin, got, err)
		}
	}
	for _, origin := range []string{
		"", "http://signage.example.org", "https://127.0.0.1", "https://localhost",
		"https://signage.example.org:443", "https://signage.example.org/path",
		"https://signage.example.org?x=1", "https://signage.example.org#fragment",
		"https://user@signage.example.org", "https://signage..example.org",
		"https://-bad.example.org", "https://*.example.org",
	} {
		if got, err := publicHost(origin); err == nil {
			t.Errorf("publicHost(%q) accepted invalid host %q", origin, got)
		}
	}
}
