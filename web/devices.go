package main

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

// Keep the hardware serial as a string, including any leading zeroes.
var serialPattern = regexp.MustCompile(`^[0-9a-fA-F]{16}$`)

func normalizeDeviceID(value string) string {
	if !serialPattern.MatchString(value) || value == "0000000000000000" {
		return ""
	}
	return strings.ToLower(value)
}

// Name is private inventory metadata. The two screen messages are public.
type deviceConfig struct {
	Name    string `json:"name"`
	Screen1 string `json:"screen1"`
	Screen2 string `json:"screen2"`
}

func parseDevices(raw string) (map[string]deviceConfig, error) {
	if raw == "" {
		return nil, nil
	}
	var entries map[string]deviceConfig
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if !json.Valid([]byte(raw)) || decoder.Decode(&entries) != nil || entries == nil {
		return nil, errors.New("SIGNAGE_DEVICES must be a JSON object keyed by Pi serial, with optional name, screen1 and screen2 strings")
	}
	devices := make(map[string]deviceConfig, len(entries))
	for key, config := range entries {
		id := normalizeDeviceID(key)
		if _, exists := devices[id]; exists || id == "" {
			return nil, errors.New("SIGNAGE_DEVICES requires distinct nonzero 16-digit hexadecimal serials")
		}
		devices[id] = config
	}
	return devices, nil
}
