package main

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
)

func signingFixture(t *testing.T) (*server, [sha256.Size]byte) {
	t.Helper()
	t.Chdir(t.TempDir())
	s := testServer(t)
	image := []byte("test boot image")
	digest := sha256.Sum256(image)
	if err := os.WriteFile(s.boot.Name()+"/boot.img", image, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("boot.sha256", fmt.Appendf(nil, "%x\n", digest), 0644); err != nil {
		t.Fatal(err)
	}
	return s, digest
}

func encodedPEM(label string, der []byte) string {
	return base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: label, Bytes: der}))
}

func TestStartupSignature(t *testing.T) {
	s, digest := signingFixture(t)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{
		encodedPEM("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(key)),
		encodedPEM("PRIVATE KEY", der),
	} {
		t.Setenv(signingKeyEnv, secret)
		s.bootSignature, err = startupSignature(s.boot)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := os.LookupEnv(signingKeyEnv); ok {
			t.Error("signing secret still in environment")
		}
		w := request(s, "GET", "/pi5/boot.sig")
		if w.Code != 200 || w.Header().Get("Content-Type") != "application/octet-stream" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("GET boot.sig returned %d %v", w.Code, w.Header())
		}
		lines := strings.Split(w.Body.String(), "\n")
		if len(lines) != 4 || lines[0] != fmt.Sprintf("%x", digest) || !strings.HasPrefix(lines[1], "ts: ") ||
			!strings.HasPrefix(lines[2], "rsa2048: ") || lines[3] != "" {
			t.Fatal("invalid boot.sig format")
		}
		if ts, err := strconv.ParseInt(lines[1][4:], 10, 64); err != nil || ts <= 0 {
			t.Fatal("invalid timestamp")
		}
		sig, err := hex.DecodeString(lines[2][9:])
		if err != nil || rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], sig) != nil {
			t.Fatal("invalid RSA signature")
		}
		head := request(s, "HEAD", "/pi5/boot.sig")
		if head.Code != 200 || head.Body.Len() != 0 || head.Header().Get("Content-Length") != strconv.Itoa(w.Body.Len()) {
			t.Errorf("HEAD boot.sig returned %d %v", head.Code, head.Header())
		}
	}
	if _, err := s.boot.Stat("boot.sig"); !os.IsNotExist(err) {
		t.Fatal("signature should only exist in memory")
	}
	if w := request(s, "POST", "/pi5/boot.sig"); w.Code != http.StatusMethodNotAllowed {
		t.Error("POST accepted")
	}
	if err := os.WriteFile(s.boot.Name()+"/boot.img", []byte("replacement"), 0644); err != nil {
		t.Fatal(err)
	}
	if w := request(s, "GET", "/pi5/boot.sig?image=other"); w.Body.String() != string(s.bootSignature) {
		t.Error("request changed the signature")
	}
	t.Setenv(signingKeyEnv, encodedPEM("PRIVATE KEY", der))
	if sig, err := startupSignature(s.boot); err == nil || sig != nil {
		t.Error("signed an image with a mismatched digest")
	}
}

func TestRejectInvalidSigningKeys(t *testing.T) {
	s, _ := signingFixture(t)
	short, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize)))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"", "bad base64!", encodedPEM("PRIVATE KEY", nil), encodedPEM("PRIVATE KEY", der),
		encodedPEM("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(short))} {
		t.Setenv(signingKeyEnv, secret)
		sig, err := startupSignature(s.boot)
		if err == nil || sig != nil || (secret != "" && strings.Contains(err.Error(), secret)) {
			t.Error("invalid secret accepted or echoed")
		}
	}
}

func TestOptInRequiresMarkerOutsideBootMount(t *testing.T) {
	t.Chdir(t.TempDir())
	s := testServer(t)
	t.Setenv(signingKeyEnv, "unused")
	if err := os.WriteFile(s.boot.Name()+"/boot.sha256", []byte("untrusted"), 0644); err != nil {
		t.Fatal(err)
	}
	if sig, err := startupSignature(s.boot); err != nil || sig != nil {
		t.Fatal("unexpected startup signing without external marker")
	}
	if err := os.WriteFile("boot.sha256", nil, 0644); err != nil {
		t.Fatal(err)
	}
	if sig, err := startupSignature(s.boot); err == nil || sig != nil {
		t.Fatal("malformed marker did not stop startup")
	}
}
