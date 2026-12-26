package main

import (
	"bytes"
	_ "embed"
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

//go:embed screen.html
var screenHTML string

//go:embed screen.css
var screenCSS string

var (
	screenTemplate = template.Must(template.New("screen").Parse(screenHTML))
	bootName       = regexp.MustCompile(`^(boot[.](img|sig)|system-[0-9a-f]{16}[.]squashfs)$`)
	nonPublic      = regexp.MustCompile(`(?i)(^|/)([.]|private/|secrets/)|[.](key|pem|p12|pfx|der|crt|conf|env|bak|sql|log|img|sig|squashfs)$`)
)

type server struct {
	site, boot    *os.Root
	bootSignature []byte
	devices       map[string]deviceConfig
	inventory     *inventory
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
	sig, err := startupSignature(boot)
	if err != nil {
		log.Fatal(err)
	}

	devices, err := parseDevices(os.Getenv("SIGNAGE_DEVICES"))
	if err != nil {
		log.Fatal(err)
	}
	inv := newInventory(os.Getenv("SIGNAGE_INVENTORY_TOKEN"), devices)
	os.Unsetenv("SIGNAGE_INVENTORY_TOKEN")
	srv := &http.Server{
		Addr:              ":8080",
		Handler:           &server{site: site, boot: boot, bootSignature: sig, devices: devices, inventory: inv},
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("Signage listening on %s", srv.Addr)
	log.Fatal(srv.ListenAndServe())
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	switch r.URL.Path {
	case "/api/heartbeat":
		s.inventory.heartbeat(w, r)
		return
	case "/api/devices":
		s.inventory.list(w, r)
		return
	}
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
	if p == "/pi5" || strings.HasPrefix(p, "/pi5/") {
		name := strings.TrimPrefix(p, "/pi5/")
		if name == "boot.sig" && s.bootSignature != nil {
			w.Header().Set("Content-Type", "application/octet-stream")
			http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(s.bootSignature))
			return
		}
		if !bootName.MatchString(name) || !serveFile(w, r, s.boot, name, true) {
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
	var device string
	if values := r.URL.Query()["device"]; len(values) == 1 {
		device = normalizeDeviceID(values[0])
	}
	if fs.ValidPath(name) && !nonPublic.MatchString(name) {
		if device != "" && serveFile(w, r, s.site, "devices/"+device+"/"+name, false) {
			return
		}
		if serveFile(w, r, s.site, name, false) {
			return
		}
	}

	switch p {
	case "/":
		target := "/screen/1/"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusFound)
	case "/screen/1/":
		renderScreen(w, r, 1, device, s.devices[device].Screen1)
	case "/screen/2/":
		renderScreen(w, r, 2, device, s.devices[device].Screen2)
	case "/screen/test.css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		http.ServeContent(w, r, "screen.css", time.Time{}, strings.NewReader(screenCSS))
	default:
		http.NotFound(w, r)
	}
}

func renderScreen(w http.ResponseWriter, r *http.Request, number int, device, message string) {
	data := struct {
		Number, HDMI    int
		Host, Path      string
		Device, Message string
	}{number, number - 1, r.Host, r.URL.Path, device, message}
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
