package main

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
)

//go:embed briefing.html briefing.css briefing.js
var briefAssets embed.FS

//go:embed screen.html screen.css
var screenAssets embed.FS

var (
	briefVersion  = assetVersion(briefAssets)
	screenVersion = assetVersion(screenAssets)
	briefTemplate = template.Must(template.New("briefing.html").Funcs(template.FuncMap{
		"briefingVersion": func() string { return briefVersion },
	}).ParseFS(briefAssets, "briefing.html"))
	screenTemplate = template.Must(template.ParseFS(screenAssets, "screen.html"))
	bootName       = regexp.MustCompile(`^(boot[.](img|sig)|system-[0-9a-f]{16}[.]squashfs)$`)
	nonPublic      = regexp.MustCompile(`(?i)(^|/)([.]|private/|secrets/)|[.](key|pem|p12|pfx|der|crt|conf|env|bak|sql|log|img|sig|squashfs)$`)
)

// Unlike the response ETag, a screen's version depends only on its embedded
// assets. New headlines and server restarts must not reload the kiosk.
func assetVersion(assets fs.FS) string {
	files, err := fs.ReadDir(assets, ".") // Sorted by name.
	if err != nil {
		panic(err)
	}
	hash := sha256.New()
	for _, file := range files {
		data, err := fs.ReadFile(assets, file.Name())
		if err != nil {
			panic(err)
		}
		fmt.Fprintf(hash, "%s:%d:", file.Name(), len(data))
		hash.Write(data)
	}
	return fmt.Sprintf("%x", hash.Sum(nil))
}

type server struct {
	site, boot     *os.Root
	bootSignatures map[string][]byte
	relay          *pi4Relay
	feeds          *feedCache
}

func main() {
	site, err := os.OpenRoot("examples")
	if err != nil {
		log.Fatal(err)
	}
	defer site.Close()
	boot, err := os.OpenRoot("boot")
	if err != nil {
		log.Fatal(err)
	}
	defer boot.Close()
	signatures, err := startupSignatures(boot)
	if err != nil {
		log.Fatal(err)
	}
	handler := &server{site: site, boot: boot, bootSignatures: signatures, feeds: newFeedCache()}
	if origin := os.Getenv("SIGNAGE_PI4_RELAY_ORIGIN"); origin != "" {
		if len(signatures) != 0 {
			log.Fatal("run the Pi 4 relay in a separate pages-only container on the LAN")
		}
		handler.relay, err = newPi4Relay(origin)
		if err != nil {
			log.Fatal(err)
		}
	}

	if origin := os.Getenv("SIGNAGE_ORIGIN"); origin != "" {
		if handler.relay != nil {
			log.Fatal("use a separate HTTP-only instance for the Pi 4 relay")
		}
		log.Fatal(servePublic(handler, origin, os.Getenv("SIGNAGE_ACME_EMAIL"), os.Getenv("SIGNAGE_ACME_CA")))
	}
	srv := newHTTPServer(":8080", handler)
	log.Printf("Signage listening on %s", srv.Addr)
	log.Fatal(srv.ListenAndServe())
}

func newHTTPServer(address string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	p := r.URL.Path
	if p == "/healthz" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte("ok\n"))
		return
	}
	log.Printf("%s %q", r.Method, p)
	if s.relay != nil {
		s.relay.ServeHTTP(w, r)
		return
	}
	if model, name, _ := strings.Cut(strings.TrimPrefix(p, "/"), "/"); model == "pi4" || model == "pi5" {
		if !bootName.MatchString(name) {
			http.NotFound(w, r)
			return
		}
		sig := s.bootSignatures[model]
		if name == "boot.sig" && sig != nil {
			w.Header().Set("Content-Type", "application/octet-stream")
			http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(sig))
			return
		}
		// Docker builds share one root filesystem. Prebuilt Pi 4 releases
		// keep every file under pi4/, including their own root filesystem.
		if model == "pi4" && !(sig != nil && strings.HasPrefix(name, "system-")) {
			name = "pi4/" + name
		}
		if !serveFile(w, r, s.boot, name, true) {
			http.NotFound(w, r)
		}
		return
	}

	// Normalize the short screen names before looking up a public override.
	switch p {
	case "/screen1", "/screen1/", "/screen/1", "/screen/1/index.html":
		p = "/screen/1/"
	case "/screen2", "/screen2/", "/screen/2", "/screen/2/index.html":
		p = "/screen/2/"
	}
	name := strings.TrimPrefix(p, "/")
	if strings.HasSuffix(p, "/") {
		name += "index.html"
	}
	if fs.ValidPath(name) && !nonPublic.MatchString(name) && serveFile(w, r, s.site, name, false) {
		return
	}

	switch p {
	case "/":
		http.Redirect(w, r, "/screen/1/", http.StatusFound)
	case "/screen/1/":
		var page bytes.Buffer
		if err := briefTemplate.Execute(&page, s.feeds.snapshot(time.Now())); err != nil {
			log.Printf("render briefing: %v", err)
			http.Error(w, "cannot render briefing", http.StatusInternalServerError)
			return
		}
		// Browser revalidation saves resending all headlines between feed updates.
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", fmt.Sprintf(`"%x"`, sha256.Sum256(page.Bytes())))
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(page.Bytes()))
	case "/screen/briefing.css", "/screen/briefing.js":
		http.ServeFileFS(w, r, briefAssets, path.Base(p))
	case "/screen/2/":
		renderScreen(w, r, 2)
	case "/screen/test.css":
		http.ServeFileFS(w, r, screenAssets, "screen.css")
	default:
		http.NotFound(w, r)
	}
}

func renderScreen(w http.ResponseWriter, r *http.Request, number int) {
	data := struct {
		Number, HDMI        int
		Host, Path, Version string
	}{number, number - 1, r.Host, r.URL.Path, screenVersion}
	var page bytes.Buffer
	if err := screenTemplate.Execute(&page, data); err != nil {
		log.Printf("render screen %d: %v", number, err)
		http.Error(w, "cannot render screen", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(page.Bytes()))
}

// Stream files from the two separate roots, with no symlinks or directory listings.
// ServeContent handles HEAD and byte ranges without buffering large OS downloads.
func serveFile(w http.ResponseWriter, r *http.Request, root *os.Root, name string, boot bool) bool {
	for current := name; current != "."; current = path.Dir(current) {
		info, err := root.Lstat(current)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
		if current == name && info.IsDir() && !boot && !strings.HasSuffix(r.URL.Path, "/") {
			redirect := *r.URL
			redirect.Path += "/"
			http.Redirect(w, r, redirect.RequestURI(), http.StatusMovedPermanently)
			return true
		}
		if current == name && !info.Mode().IsRegular() {
			return false
		}
	}
	file, err := root.Open(name)
	if err != nil {
		return false
	}
	defer file.Close()
	if boot {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	http.ServeContent(w, r, name, time.Time{}, file)
	return true
}
