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
	"path"
	"time"
)

const (
	signingKeyEnv     = "SIGNAGE_BOOT_KEY_B64"
	signingKeyFileEnv = "SIGNAGE_BOOT_KEY_FILE"
)

// Verify both releases before signing either one. Only the signatures reach
// the HTTP handler. Marker files live outside the boot mount.
func startupSignatures(boot *os.Root) (map[string][]byte, error) {
	encoded := os.Getenv(signingKeyEnv)
	filename := os.Getenv(signingKeyFileEnv)
	os.Unsetenv(signingKeyEnv)
	os.Unsetenv(signingKeyFileEnv)
	pi5, err := verifiedDigest(boot, "boot.sha256", "boot.img")
	if err != nil {
		return nil, err
	}
	pi4, err := verifiedDigest(boot, "pi4.sha256", "pi4/boot.img")
	if err != nil {
		return nil, err
	}
	if pi5 == nil {
		if pi4 != nil {
			return nil, errors.New("pi4.sha256 requires boot.sha256")
		}
		return nil, nil // Prebuilt releases supply boot.sig alongside each boot.img.
	}
	key, err := loadSigningKey(encoded, filename)
	if err != nil {
		return nil, err
	}
	signatures := make(map[string][]byte)
	for model, digest := range map[string][]byte{"pi5": pi5, "pi4": pi4} {
		if digest == nil {
			continue // Legacy Pi 5-only build.
		}
		sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest)
		if err != nil {
			return nil, fmt.Errorf("failed to sign %s boot.img", model)
		}
		// rpi-eeprom-digest -k emits lowercase hex with a Unix timestamp.
		signatures[model] = fmt.Appendf(nil, "%x\nts: %d\nrsa2048: %x\n", digest, time.Now().Unix(), sig)
	}
	return signatures, nil
}

func verifiedDigest(boot *os.Root, marker, name string) ([]byte, error) {
	info, err := os.Lstat(marker)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() != 2*sha256.Size+1 {
		return nil, fmt.Errorf("invalid %s marker", marker)
	}
	want, err := os.ReadFile(marker)
	if err != nil {
		return nil, err
	}
	if dir := path.Dir(name); dir != "." {
		info, err = boot.Lstat(dir)
		if err != nil || !info.IsDir() {
			return nil, fmt.Errorf("missing or invalid boot/%s directory", dir)
		}
	}
	info, err = boot.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, fmt.Errorf("missing or invalid boot/%s", name)
	}
	image, err := boot.Open(name)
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
		return nil, fmt.Errorf("boot/%s does not match %s", name, marker)
	}
	return digest, nil
}

func loadSigningKey(encoded, filename string) (*rsa.PrivateKey, error) {
	var raw []byte
	var err error
	switch {
	case encoded != "" && filename != "":
		return nil, errors.New("set only one of " + signingKeyEnv + " and " + signingKeyFileEnv)
	case filename != "":
		info, statErr := os.Stat(filename)
		if statErr != nil || !info.Mode().IsRegular() {
			return nil, errors.New(signingKeyFileEnv + " must point to a readable PEM file")
		}
		raw, err = os.ReadFile(filename)
		if err != nil {
			return nil, errors.New("cannot read " + signingKeyFileEnv)
		}
	case encoded != "":
		raw, err = base64.StdEncoding.Strict().DecodeString(encoded)
		if err != nil {
			return nil, errors.New(signingKeyEnv + " must contain base64-encoded PEM")
		}
	default:
		return nil, errors.New("set " + signingKeyFileEnv + " or " + signingKeyEnv + " as a runtime secret for this image")
	}
	defer clear(raw)
	invalidKey := errors.New("expected an RSA-2048 private PEM key for boot signing")
	block, rest := pem.Decode(raw)
	if block == nil || len(bytes.TrimSpace(rest)) != 0 {
		return nil, invalidKey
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
		return nil, invalidKey
	}
	return key, nil
}
