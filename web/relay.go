package main

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// The Pi 4 EEPROM cannot use a custom HTTPS trust root. A LAN instance can
// forward just the two signed boot files. Linux contacts the origin directly.
type pi4Relay struct {
	origin string
	client http.Client
}

func newPi4Relay(origin string) (*pi4Relay, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		(u.EscapedPath() != "" && u.EscapedPath() != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("SIGNAGE_PI4_RELAY_ORIGIN requires an HTTPS origin without credentials, path or query")
	}
	return &pi4Relay{
		origin: "https://" + u.Host,
		client: http.Client{
			Timeout:       2 * time.Minute,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func (p *pi4Relay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var limit int64
	switch r.URL.Path {
	case "/pi4/boot.img":
		limit = 160 << 20
	case "/pi4/boot.sig":
		limit = 4096
	default:
		http.NotFound(w, r)
		return
	}
	// The outer handler admits only GET and HEAD. Never pass client headers,
	// credentials, query parameters, or a request body to the origin.
	req, err := http.NewRequestWithContext(r.Context(), r.Method, p.origin+r.URL.Path, nil)
	if err != nil {
		http.Error(w, "invalid boot origin", http.StatusBadGateway)
		return
	}
	req.Header.Set("Accept-Encoding", "identity")
	res, err := p.client.Do(req)
	if err != nil {
		http.Error(w, "cannot reach boot origin", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ContentLength <= 0 || res.ContentLength > limit ||
		res.Header.Get("Content-Encoding") != "" {
		http.Error(w, "expected an uncompressed boot file with a valid length", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(res.ContentLength, 10))
	if r.Method == http.MethodGet {
		io.Copy(w, res.Body)
	}
}
