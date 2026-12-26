package main

import (
	"context"
	"crypto/tls"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/caddyserver/certmagic"
)

// Only the Pi 4 bootloader needs plaintext access. Its signed manifest points
// the Linux initramfs at the HTTPS origin for the much larger OS download.
func firmwareHTTP(next http.Handler, origin string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.EscapedPath()
		if (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
			(path == "/pi4/boot.img" || path == "/pi4/boot.sig") {
			next.ServeHTTP(w, r)
			return
		}
		// The configured origin fixes the authority even for a forged Host.
		http.Redirect(w, r, origin+r.URL.RequestURI(), http.StatusPermanentRedirect)
	})
}

var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func publicHost(origin string) (string, error) {
	invalid := errors.New("SIGNAGE_ORIGIN at runtime must be https:// followed by a DNS name without port or path")
	host, ok := strings.CutPrefix(strings.TrimSuffix(strings.ToLower(origin), "/"), "https://")
	if !ok || len(host) > 253 || !strings.Contains(host, ".") || net.ParseIP(host) != nil {
		return "", invalid
	}
	for _, label := range strings.Split(host, ".") {
		if !dnsLabel.MatchString(label) {
			return "", invalid
		}
	}
	return host, nil
}

func servePublic(handler http.Handler, origin, email, ca string) error {
	host, err := publicHost(origin)
	if err != nil {
		return err
	}
	if ca != "" {
		u, err := url.Parse(ca)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
			return errors.New("SIGNAGE_ACME_CA must be an HTTPS directory URL")
		}
	}

	// Return this same config during renewal, including its issuer preference.
	var cfg *certmagic.Config
	cache := certmagic.NewCache(certmagic.CacheOptions{
		GetConfigForCert: func(certmagic.Certificate) (*certmagic.Config, error) { return cfg, nil },
	})
	defer cache.Stop()
	cfg = certmagic.New(cache, certmagic.Config{
		DefaultServerName: host, // Firmware clients may omit SNI.
		KeySource:         certmagic.StandardKeyGenerator{KeyType: certmagic.RSA2048},
	})
	issuer := certmagic.NewACMEIssuer(cfg, certmagic.ACMEIssuer{
		CA: ca, Email: email, Agreed: true,
		AltHTTPPort: 8080, DisableTLSALPNChallenge: true,
		// Pi 5 stores one trusted root in EEPROM.
		PreferredChains: certmagic.ChainPreference{RootCommonName: []string{"ISRG Root X1"}},
	})
	cfg.Issuers = []certmagic.Issuer{issuer}

	plain := newHTTPServer(":8080", issuer.HTTPChallengeHandler(firmwareHTTP(handler, "https://"+host)))
	secure := newHTTPServer(":8443", handler)
	secure.TLSConfig = &tls.Config{GetCertificate: cfg.GetCertificate, MinVersion: tls.VersionTLS12}

	// Own the challenge port before starting ACME so the solver shares the
	// firmware listener. Never request a certificate for a client-supplied host.
	httpLn, err := net.Listen("tcp", plain.Addr)
	if err != nil {
		return err
	}
	defer httpLn.Close()
	tlsLn, err := net.Listen("tcp", secure.Addr)
	if err != nil {
		return err
	}
	defer tlsLn.Close()

	errs := make(chan error, 2)
	go func() { errs <- plain.Serve(httpLn) }()
	go func() { errs <- secure.ServeTLS(tlsLn, "", "") }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := cfg.ManageAsync(ctx, []string{host}); err != nil {
		return err
	}
	log.Printf("Signage HTTP %s, HTTPS %s, managing certificate for %s", plain.Addr, secure.Addr, host)
	return <-errs
}
