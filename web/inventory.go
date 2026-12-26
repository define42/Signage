package main

import (
	"container/list"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxDiscovered = 1024
	heartbeatTTL  = 90 * time.Second
)

type inventory struct {
	tokenHash [sha256.Size]byte
	now       func() time.Time

	mu         sync.Mutex
	devices    map[string]*presence
	discovered list.List // Oldest first. Configured devices never enter this list.
}

type presence struct {
	name string
	seen time.Time
	elem *list.Element
}

type deviceStatus struct {
	Device   string     `json:"device"`
	Name     string     `json:"name"`
	LastSeen *time.Time `json:"last_seen"`
	Online   bool       `json:"online"`
}

func newInventory(token string, devices map[string]deviceConfig) *inventory {
	if token == "" {
		return nil
	}
	i := &inventory{
		tokenHash: sha256.Sum256([]byte(token)),
		now:       time.Now,
		devices:   make(map[string]*presence, len(devices)),
	}
	for id, config := range devices {
		i.devices[id] = &presence{name: config.Name}
	}
	return i
}

// A public heartbeat reports activity only. A serial is never a credential.
func (i *inventory) heartbeat(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if i == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" {
		http.Error(w, "expected form data", http.StatusUnsupportedMediaType)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "heartbeat too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "invalid heartbeat", http.StatusBadRequest)
		}
		return
	}
	// Parse just the bounded body. FormValue would also accept URL parameters.
	form, err := url.ParseQuery(string(body))
	id := normalizeDeviceID(form.Get("device"))
	if err != nil || len(form) != 1 || len(form["device"]) != 1 || id == "" {
		http.Error(w, "expected one device serial", http.StatusBadRequest)
		return
	}
	i.record(id)
	w.WriteHeader(http.StatusNoContent)
}

func (i *inventory) record(id string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	p := i.devices[id]
	if p == nil {
		if i.discovered.Len() == maxDiscovered {
			oldest := i.discovered.Remove(i.discovered.Front()).(string)
			delete(i.devices, oldest)
		}
		p = &presence{elem: i.discovered.PushBack(id)}
		i.devices[id] = p
	} else if p.elem != nil {
		i.discovered.MoveToBack(p.elem)
	}
	p.seen = i.now()
}

func (i *inventory) list(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if i == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	hash := sha256.Sum256([]byte(token))
	if len(r.Header.Values("Authorization")) != 1 || !strings.EqualFold(scheme, "Bearer") ||
		subtle.ConstantTimeCompare(hash[:], i.tokenHash[:]) != 1 {
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	rows := i.snapshot()
	sort.Slice(rows, func(a, b int) bool { return rows[a].Device < rows[b].Device })
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(rows)
}

func (i *inventory) snapshot() []deviceStatus {
	i.mu.Lock()
	defer i.mu.Unlock()
	now := i.now()
	rows := make([]deviceStatus, 0, len(i.devices))
	for id, p := range i.devices {
		row := deviceStatus{Device: id, Name: p.name}
		if !p.seen.IsZero() {
			stamp := p.seen.UTC()
			row.LastSeen = &stamp
			row.Online = now.Sub(p.seen) < heartbeatTTL
		}
		rows = append(rows, row)
	}
	return rows
}
