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
	t.Setenv(signingKeyEnv, "")
	t.Setenv(signingKeyFileEnv, "")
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
		s.bootSignatures, err = startupSignatures(s.boot)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := os.LookupEnv(signingKeyEnv); ok {
			t.Error("signing secret still in environment")
		}
		verifyBootSignature(t, s, "pi5", digest, &key.PublicKey)
		if w := request(s, "GET", "/pi4/boot.sig"); w.Code != 404 {
			t.Fatal("Pi 5-only release leaked a Pi 4 signature")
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
	if w := request(s, "GET", "/pi5/boot.sig?image=other"); w.Body.String() != string(s.bootSignatures["pi5"]) {
		t.Error("request changed the signature")
	}
	t.Setenv(signingKeyEnv, encodedPEM("PRIVATE KEY", der))
	if sig, err := startupSignatures(s.boot); err == nil || sig != nil {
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
		sig, err := startupSignatures(s.boot)
		if err == nil || sig != nil || (secret != "" && strings.Contains(err.Error(), secret)) {
			t.Error("invalid secret accepted or echoed")
		}
	}
}

func TestSigningKeyFile(t *testing.T) {
	s, digest := signingFixture(t)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	filename := t.TempDir() + "/test.pem"
	for _, block := range []pem.Block{
		{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)},
		{Type: "PRIVATE KEY", Bytes: der},
	} {
		if err := os.WriteFile(filename, pem.EncodeToMemory(&block), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv(signingKeyFileEnv, filename)
		s.bootSignatures, err = startupSignatures(s.boot)
		if err != nil {
			t.Fatal(err)
		}
		verifyBootSignature(t, s, "pi5", digest, &key.PublicKey)
		assertSigningEnvCleared(t)
	}
	encoded := encodedPEM("PRIVATE KEY", der)
	t.Setenv(signingKeyEnv, encoded)
	t.Setenv(signingKeyFileEnv, filename)
	if sig, err := startupSignatures(s.boot); err == nil || sig != nil ||
		strings.Contains(err.Error(), encoded) || strings.Contains(err.Error(), filename) {
		t.Error("conflicting signing inputs accepted or echoed")
	}
	assertSigningEnvCleared(t)
}

func TestRejectInvalidSigningKeyFile(t *testing.T) {
	s, _ := signingFixture(t)
	dir := t.TempDir()
	const invalid = "invalid-private-key-data"
	if err := os.WriteFile(dir+"/invalid.pem", []byte(invalid), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{dir + "/missing.pem", dir, dir + "/invalid.pem"} {
		t.Setenv(signingKeyFileEnv, name)
		if sig, err := startupSignatures(s.boot); err == nil || sig != nil ||
			strings.Contains(err.Error(), invalid) || strings.Contains(err.Error(), name) {
			t.Error("invalid signing file accepted or echoed")
		}
		assertSigningEnvCleared(t)
	}
}

func assertSigningEnvCleared(t *testing.T) {
	t.Helper()
	for _, key := range []string{signingKeyEnv, signingKeyFileEnv} {
		if _, ok := os.LookupEnv(key); ok {
			t.Errorf("%s still set", key)
		}
	}
}

func TestDockerPi4AndPi5(t *testing.T) {
	s, pi5 := signingFixture(t)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	secret := encodedPEM("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(key))
	image := []byte("pi4 boot image")
	pi4 := sha256.Sum256(image)
	if err := s.boot.Mkdir("pi4", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.boot.Name()+"/pi4/boot.img", image, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("pi4.sha256", fmt.Appendf(nil, "%x\n", pi4), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(signingKeyEnv, secret)
	s.bootSignatures, err = startupSignatures(s.boot)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := os.LookupEnv(signingKeyEnv); ok {
		t.Error("signing secret still in environment")
	}
	verifyBootSignature(t, s, "pi4", pi4, &key.PublicKey)
	verifyBootSignature(t, s, "pi5", pi5, &key.PublicKey)
	if _, err := s.boot.Stat("pi4/boot.sig"); !os.IsNotExist(err) {
		t.Fatal("Pi 4 signature should only exist in memory")
	}
	const root = "system-1234567890abcdef.squashfs"
	if err := os.WriteFile(s.boot.Name()+"/"+root, []byte("shared"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, model := range []string{"pi4", "pi5"} {
		w := request(s, "GET", "/"+model+"/"+root)
		if w.Code != 200 || w.Body.String() != "shared" {
			t.Errorf("%s could not access the shared root", model)
		}
	}
	if err := os.WriteFile(s.boot.Name()+"/pi4/boot.img", []byte("modified"), 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(signingKeyEnv, secret)
	if sigs, err := startupSignatures(s.boot); err == nil || sigs != nil {
		t.Fatal("accepted a modified Pi 4 image")
	}
}

func TestRejectPi4SigningThroughSymlink(t *testing.T) {
	s, digest := signingFixture(t)
	if err := os.WriteFile("pi4.sha256", fmt.Appendf(nil, "%x\n", digest), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(".", s.boot.Name()+"/pi4"); err != nil {
		t.Fatal(err)
	}
	if digest, err := verifiedDigest(s.boot, "pi4.sha256", "pi4/boot.img"); err == nil || digest != nil {
		t.Error("accepted a symlinked Pi 4 directory")
	}
}

func TestOptInRequiresMarkerOutsideBootMount(t *testing.T) {
	t.Chdir(t.TempDir())
	s := testServer(t)
	t.Setenv(signingKeyEnv, "unused")
	t.Setenv(signingKeyFileEnv, "nonexistent.pem")
	if err := os.WriteFile(s.boot.Name()+"/boot.sha256", []byte("untrusted"), 0644); err != nil {
		t.Fatal(err)
	}
	if sig, err := startupSignatures(s.boot); err != nil || sig != nil {
		t.Fatal("unexpected startup signing without external marker")
	}
	assertSigningEnvCleared(t)
	if err := os.WriteFile("boot.sha256", nil, 0644); err != nil {
		t.Fatal(err)
	}
	if sig, err := startupSignatures(s.boot); err == nil || sig != nil {
		t.Fatal("malformed marker did not stop startup")
	}
}

func verifyBootSignature(t *testing.T, s *server, model string, digest [sha256.Size]byte, key *rsa.PublicKey) {
	t.Helper()
	w := request(s, "GET", "/"+model+"/boot.sig")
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
	if err != nil || rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig) != nil {
		t.Fatal("invalid RSA signature")
	}
	head := request(s, "HEAD", "/"+model+"/boot.sig")
	if head.Code != 200 || head.Body.Len() != 0 || head.Header().Get("Content-Length") != strconv.Itoa(w.Body.Len()) {
		t.Errorf("HEAD boot.sig returned %d %v", head.Code, head.Header())
	}
}
