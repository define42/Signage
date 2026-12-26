package main

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

const signingKeyEnv = "SIGNAGE_BOOT_KEY_B64"

// Only an image built with a digest outside the boot mount opts in. The HTTP
// handler receives just the signature, never the key or a signing function.
func startupSignature(boot *os.Root) ([]byte, error) {
	encoded := os.Getenv(signingKeyEnv)
	os.Unsetenv(signingKeyEnv)
	const marker = "boot.sha256"
	info, err := os.Lstat(marker)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil // Existing releases supply boot.sig alongside boot.img.
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() != 2*sha256.Size+1 {
		return nil, errors.New("invalid boot.sha256 marker")
	}
	want, err := os.ReadFile(marker)
	if err != nil {
		return nil, err
	}
	info, err = boot.Lstat("boot.img")
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, errors.New("missing or invalid boot/boot.img")
	}
	image, err := boot.Open("boot.img")
	if err != nil {
		return nil, err
	}
	defer image.Close()
	h := sha256.New()
	if _, err := io.Copy(h, image); err != nil {
		return nil, err
	}
	digest := h.Sum(nil)
	if !bytes.Equal(want, fmt.Appendf(nil, "%x\n", digest)) {
		return nil, errors.New("boot/boot.img does not match boot.sha256")
	}
	if encoded == "" {
		return nil, errors.New("set " + signingKeyEnv + " as a runtime secret for this image")
	}
	key := parseSigningKey(encoded)
	if key == nil {
		return nil, errors.New(signingKeyEnv + " must contain a base64-encoded RSA-2048 private PEM key")
	}
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest)
	if err != nil {
		return nil, errors.New("failed to sign boot.img")
	}
	// rpi-eeprom-digest -k emits lowercase hex with a Unix timestamp.
	return fmt.Appendf(nil, "%x\nts: %d\nrsa2048: %x\n", digest, time.Now().Unix(), sig), nil
}

func parseSigningKey(encoded string) *rsa.PrivateKey {
	raw, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return nil
	}
	block, rest := pem.Decode(raw)
	if block == nil || len(bytes.TrimSpace(rest)) != 0 {
		return nil
	}
	var key *rsa.PrivateKey
	switch block.Type {
	case "RSA PRIVATE KEY":
		key, err = x509.ParsePKCS1PrivateKey(block.Bytes)
	case "PRIVATE KEY":
		var parsed any
		parsed, err = x509.ParsePKCS8PrivateKey(block.Bytes)
		key, _ = parsed.(*rsa.PrivateKey)
	}
	if err != nil || key == nil || key.N.BitLen() != 2048 || key.Validate() != nil {
		return nil
	}
	return key
}
