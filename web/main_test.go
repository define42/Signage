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
	return &server{site: openRoot(), boot: openRoot()}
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
	for _, number := range []int{1, 2} {
		for _, route := range []string{"/screen%d", "/screen%d/", "/screen/%d/", "/screen/%d", "/screen/%d/index.html"} {
			path := fmt.Sprintf(route, number)
			w := request(s, http.MethodGet, path)
			if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
				t.Fatalf("GET %s: %d %v", path, w.Code, w.Header())
			}
			for _, text := range []string{
				"display.example.org:8080", fmt.Sprintf("<h1>Screen %d</h1>", number),
				fmt.Sprintf("HDMI %d", number-1), "<span>" + path + "</span>",
				`href="/screen/test.css"`,
			} {
				if !strings.Contains(w.Body.String(), text) {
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
	if !strings.Contains(request(s, "GET", "/screen2").Body.String(), "Screen 2") {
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
