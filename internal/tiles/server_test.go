package tiles

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func pngData() []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1, 1)))
	return b.Bytes()
}
func tileServer(t *testing.T, h http.HandlerFunc) (*Server, *httptest.Server) {
	t.Helper()
	up := httptest.NewServer(h)
	t.Cleanup(up.Close)
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.upstream = up.URL
	return s, up
}
func TestIdentityAndPersistentCache(t *testing.T) {
	var count atomic.Int32
	s, _ := tileServer(t, func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		if r.URL.Path != "/13/5846/3000.png" || r.UserAgent() != UserAgent || r.Header.Get("Cache-Control") != "" || r.Header.Get("Pragma") != "" {
			t.Errorf("noncompliant upstream request: %+v", r)
		}
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Header().Set("ETag", "\"tile1\"")
		w.Write(pngData())
	})
	request := func(h http.Handler) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", Prefix+"13/5846/3000.png", nil))
		return w
	}
	if w := request(s); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" {
		t.Fatal(w.Code, w.Body.String())
	}
	restarted, err := New(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	restarted.upstream = s.upstream
	if w := request(restarted); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if count.Load() != 1 {
		t.Fatal("cache was bypassed", count.Load())
	}
}
func TestExpiredTileConditional304(t *testing.T) {
	var calls int
	s, _ := tileServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("If-None-Match") != "old" || r.Header.Get("If-Modified-Since") != "Wed, 01 Jan 2025 00:00:00 GMT" {
			t.Error("conditional headers missing")
		}
		w.Header().Set("Cache-Control", "max-age=600")
		w.WriteHeader(304)
	})
	s.save("1/1/1.png", tile{Data: pngData(), ETag: "old", Modified: "Wed, 01 Jan 2025 00:00:00 GMT", Expires: time.Now().Add(-time.Hour), Store: true})
	a, err := s.get(t.Context(), "1/1/1.png")
	if err != nil || !a.Expires.After(time.Now()) || !validPNG(a.Data) {
		t.Fatal(err)
	}
	if _, err = s.get(t.Context(), "1/1/1.png"); err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
}
func TestRejectionNeverCachedAndNoFallback(t *testing.T) {
	var calls int
	s, _ := tileServer(t, func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(403); w.Write(pngData()) })
	for j := 0; j < 2; j++ {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", Prefix+"1/1/1.png", nil))
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
	if calls != 2 {
		t.Fatal("403 was cached")
	}
	if _, ok := s.read("1/1/1.png"); ok {
		t.Fatal("rejection persisted")
	}
}
func TestTilePathValidationAndMiddleware(t *testing.T) {
	s, _ := tileServer(t, func(w http.ResponseWriter, r *http.Request) { t.Error("invalid path reached upstream") })
	for _, path := range []string{Prefix + "../foo.png", Prefix + "20/1/1.png", Prefix + "1/2/1.png", Prefix + "1/-1/1.png", Prefix + "01/1/1.png", Prefix + "1/1/1.png?url=https://example.org"} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 404 {
			t.Fatal(path, w.Code)
		}
	}
	w := httptest.NewRecorder()
	s.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })).ServeHTTP(w, httptest.NewRequest("GET", "/other", nil))
	if w.Code != 204 {
		t.Fatal(w.Code)
	}
}
func TestCoalescedViewportRequests(t *testing.T) {
	var calls atomic.Int32
	s, _ := tileServer(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.Write(pngData()) })
	var group sync.WaitGroup
	for j := 0; j < 12; j++ {
		group.Go(func() {
			if _, err := s.get(t.Context(), "1/1/1.png"); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if calls.Load() != 1 {
		t.Fatal("duplicate requests", calls.Load())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.get(ctx, "2/1/1.png"); err == nil {
		t.Fatal("cancelled request sent")
	}
}
func TestCachePolicy(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		cc      string
		seconds int
		store   bool
	}{{"", 604800, true}, {"max-age=60", 60, true}, {"no-cache", 0, true}, {"no-store", 0, false}} {
		h := http.Header{}
		h.Set("Cache-Control", tc.cc)
		expires, store := expiry(h, now)
		if store != tc.store || int(expires.Sub(now).Seconds()) != tc.seconds {
			t.Fatal(tc, expires, store)
		}
	}
}
func TestLiveSingleOSMTile(t *testing.T) {
	if os.Getenv("ALMATY_TILE_ONLINE") != "1" {
		t.Skip("set ALMATY_TILE_ONLINE=1 for one policy-compliant tile request")
	}
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tile, err := s.get(t.Context(), "13/5846/3000.png")
	if err != nil {
		t.Fatal(err)
	}
	if !validPNG(tile.Data) {
		t.Fatal("upstream did not return a PNG")
	}
	t.Logf("OSM tile OK; bytes=%d; cache expires=%s", len(tile.Data), tile.Expires.Format(time.RFC3339))
}

func Test304PreservesRevalidationRequirement(t *testing.T) {
	s, _ := tileServer(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(304) })
	s.save("1/1/1.png", tile{Data: pngData(), ETag: "old", Expires: time.Now().Add(-time.Hour), Store: true, CacheControl: "no-cache"})
	result, err := s.get(t.Context(), "1/1/1.png")
	if err != nil {
		t.Fatal(err)
	}
	if result.Expires.After(time.Now()) {
		t.Fatal("304 without cache headers discarded no-cache directive")
	}
}
