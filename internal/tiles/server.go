// Package tiles loads only the map tiles requested by the current viewport.
// OSM requests identify the native app and honor persistent HTTP caching.
package tiles

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const UserAgent = "AlmatyTransitScope/1.0 (native desktop map viewer)"
const Prefix = "/map-tiles/"
const maxTileBytes = 2 << 20

type tile struct {
	Data                      []byte
	ETag, Modified            string
	Expires                   time.Time
	Store                     bool
	CacheControl, HTTPExpires string
}
type Server struct {
	dir, upstream string
	client        *http.Client
	slots         chan struct{}
	mu            sync.Mutex
	active        map[string]chan struct{}
}

func New(directory string) (*Server, error) {
	if directory == "" {
		return nil, errors.New("tile cache directory is required")
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	return &Server{dir: directory, upstream: "https://tile.openstreetmap.org", client: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, slots: make(chan struct{}, 4), active: make(map[string]chan struct{})}, nil
}

// Middleware also intercepts requests before the Wails development proxy.
func (s *Server) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, Prefix) {
			s.ServeHTTP(w, r)
		} else {
			next.ServeHTTP(w, r)
		}
	})
}
func tilePath(path string) (string, bool) {
	if !strings.HasPrefix(path, Prefix) || !strings.HasSuffix(path, ".png") {
		return "", false
	}
	parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(path, Prefix), ".png"), "/")
	if len(parts) != 3 {
		return "", false
	}
	v := [3]int{}
	for j, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || strconv.Itoa(n) != p {
			return "", false
		}
		v[j] = n
	}
	if v[0] > 19 || v[1] >= 1<<v[0] || v[2] >= 1<<v[0] {
		return "", false
	}
	return fmt.Sprintf("%d/%d/%d.png", v[0], v[1], v[2]), true
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		http.Error(w, "method not allowed", 405)
		return
	}
	path, ok := tilePath(r.URL.Path)
	if !ok || r.URL.RawQuery != "" {
		http.NotFound(w, r)
		return
	}
	t, err := s.get(r.Context(), path)
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		var rejected *upstreamError
		if errors.As(err, &rejected) {
			http.Error(w, "OpenStreetMap tile request rejected", rejected.status)
		} else {
			http.Error(w, "map tile temporarily unavailable", http.StatusBadGateway)
		}
		return
	}
	remaining := max(0, int(time.Until(t.Expires).Seconds()))
	w.Header().Set("Content-Type", "image/png")
	if t.Store {
		w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d", remaining))
	} else {
		w.Header().Set("Cache-Control", "no-store")
	}
	if t.ETag != "" {
		w.Header().Set("ETag", t.ETag)
	}
	if t.Modified != "" {
		w.Header().Set("Last-Modified", t.Modified)
	}
	if t.ETag != "" && r.Header.Get("If-None-Match") == t.ETag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Write(t.Data)
}
func (s *Server) filename(path string) string {
	return filepath.Join(s.dir, strings.ReplaceAll(path, "/", "_")+".json")
}
func validPNG(data []byte) bool {
	return len(data) >= 8 && bytes.Equal(data[:8], []byte{137, 80, 78, 71, 13, 10, 26, 10})
}
func (s *Server) read(path string) (tile, bool) {
	f, err := os.Open(s.filename(path))
	if err != nil {
		return tile{}, false
	}
	defer f.Close()
	var t tile
	if json.NewDecoder(io.LimitReader(f, 3*maxTileBytes)).Decode(&t) != nil || len(t.Data) > maxTileBytes || !validPNG(t.Data) || !t.Store {
		return tile{}, false
	}
	return t, true
}
func (s *Server) get(ctx context.Context, path string) (tile, error) {
	if t, ok := s.read(path); ok && time.Now().Before(t.Expires) {
		return t, nil
	}
	s.mu.Lock()
	if wait, ok := s.active[path]; ok {
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return tile{}, ctx.Err()
		case <-wait:
			return s.get(ctx, path)
		}
	}
	done := make(chan struct{})
	s.active[path] = done
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.active, path); close(done); s.mu.Unlock() }()
	old, exists := s.read(path)
	if exists && time.Now().Before(old.Expires) {
		return old, nil
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return tile{}, ctx.Err()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.upstream+"/"+path, nil)
	if err != nil {
		return tile{}, err
	}
	req.Header.Set("User-Agent", UserAgent)
	if exists {
		if old.ETag != "" {
			req.Header.Set("If-None-Match", old.ETag)
		}
		if old.Modified != "" {
			req.Header.Set("If-Modified-Since", old.Modified)
		}
	}
	res, err := s.client.Do(req)
	if err != nil {
		return tile{}, err
	}
	defer res.Body.Close()
	t := old
	switch res.StatusCode {
	case http.StatusNotModified:
		if !exists {
			return tile{}, errors.New("unexpected tile 304")
		}
	case http.StatusOK:
		data, err := io.ReadAll(io.LimitReader(res.Body, maxTileBytes+1))
		if err != nil {
			return tile{}, err
		}
		if len(data) > maxTileBytes || !validPNG(data) {
			return tile{}, errors.New("invalid tile image")
		}
		t = tile{Data: data}
	default:
		status := http.StatusBadGateway
		if res.StatusCode == 403 || res.StatusCode == 429 {
			status = res.StatusCode
		}
		return tile{}, &upstreamError{status: status}
	}
	if value := res.Header.Get("ETag"); value != "" {
		t.ETag = value
	}
	if value := res.Header.Get("Last-Modified"); value != "" {
		t.Modified = value
	}
	if res.StatusCode == http.StatusOK || res.Header.Get("Cache-Control") != "" {
		t.CacheControl = res.Header.Get("Cache-Control")
	}
	if res.StatusCode == http.StatusOK || res.Header.Get("Expires") != "" {
		t.HTTPExpires = res.Header.Get("Expires")
	}
	headers := res.Header.Clone()
	headers.Set("Cache-Control", t.CacheControl)
	headers.Set("Expires", t.HTTPExpires)
	t.Expires, t.Store = expiry(headers, time.Now())
	if t.Store {
		if err := s.save(path, t); err != nil {
			return tile{}, fmt.Errorf("cache tile: %w", err)
		}
	} else {
		os.Remove(s.filename(path))
	}
	return t, nil
}

type upstreamError struct{ status int }

func (e *upstreamError) Error() string { return fmt.Sprintf("tile upstream status %d", e.status) }
func expiry(h http.Header, now time.Time) (time.Time, bool) {
	cc := strings.ToLower(h.Get("Cache-Control"))
	for _, directive := range strings.Split(cc, ",") {
		if strings.TrimSpace(directive) == "no-store" {
			return now, false
		}
	}
	for _, directive := range strings.Split(cc, ",") {
		if strings.TrimSpace(directive) == "no-cache" {
			return now, true
		}
	}
	for _, directive := range strings.Split(cc, ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(directive), "=")
		if ok && key == "max-age" {
			seconds, err := strconv.ParseInt(strings.Trim(value, "\""), 10, 64)
			if err == nil && seconds >= 0 && seconds <= 31536000 {
				age, _ := strconv.ParseInt(h.Get("Age"), 10, 64)
				return now.Add(time.Duration(max(0, seconds-max(0, age))) * time.Second), true
			}
		}
	}
	if expires, err := http.ParseTime(h.Get("Expires")); err == nil {
		return expires, true
	}
	return now.Add(7 * 24 * time.Hour), true
}
func (s *Server) save(path string, t tile) error {
	f, err := os.CreateTemp(s.dir, ".tile-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = json.NewEncoder(f).Encode(t); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(name, s.filename(path))
}
