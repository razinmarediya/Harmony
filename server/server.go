package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"sync/atomic"
	"time"
)

// config is everything the server reads from the environment.
type config struct {
	Port              string
	FeaturesPath      string
	VectorsPath       string
	ClustersPath      string
	NormalizationPath string

	AllowedOrigins string  // ALLOWED_ORIGINS: comma-separated; empty = any
	RateLimitRPS   float64 // RATE_LIMIT_RPS per client; 0 disables
	RateLimitBurst float64 // RATE_LIMIT_BURST
	ClientIPHeader string  // CLIENT_IP_HEADER: e.g. X-Forwarded-For behind a proxy
	MaxScans       int     // MAX_CONCURRENT_SCANS: full-catalog scans in flight

	Archive *dataArchive // DATA_ARCHIVE_*: optional startup download
}

func configFromEnv() (config, error) {
	c := config{
		Port:              envOr("PORT", "8080"),
		FeaturesPath:      envOr("FEATURES_PATH", "data/features.json"),
		VectorsPath:       envOr("VECTORS_PATH", "data/vectors.bin"),
		ClustersPath:      envOr("CLUSTERS_PATH", "data/clusters.json"),
		NormalizationPath: envOr("NORMALIZATION_PATH", "data/normalization.json"),
		AllowedOrigins:    os.Getenv("ALLOWED_ORIGINS"),
		ClientIPHeader:    os.Getenv("CLIENT_IP_HEADER"),
	}
	var err error
	if c.RateLimitRPS, err = envFloat("RATE_LIMIT_RPS", 10); err != nil {
		return c, err
	}
	if c.RateLimitBurst, err = envFloat("RATE_LIMIT_BURST", 30); err != nil {
		return c, err
	}
	maxScans, err := envFloat("MAX_CONCURRENT_SCANS", 64)
	if err != nil {
		return c, err
	}
	c.MaxScans = int(maxScans)
	if c.MaxScans < 1 {
		return c, fmt.Errorf("MAX_CONCURRENT_SCANS must be at least 1")
	}
	if c.Archive, err = dataArchiveFromEnv(); err != nil {
		return c, err
	}
	return c, nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envFloat(key string, def float64) (float64, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 0 {
		return 0, fmt.Errorf("%s must be a non-negative number, got %q", key, v)
	}
	return f, nil
}

// server owns the HTTP surface. It starts serving before the catalog has
// loaded -- on a small instance, downloading and indexing 1.1M tracks takes
// a while -- answering /health immediately, and the API with 503 +
// Retry-After until the catalog is swapped in. /ready reports which state
// it's in, so a platform can hold traffic or a deploy until it's 200.
type server struct {
	cfg     config
	api     atomic.Pointer[http.Handler]
	limiter *rateLimiter
	scans   *scanLimiter
}

func newServer(cfg config) *server {
	s := &server{cfg: cfg, scans: newScanLimiter(cfg.MaxScans, 5*time.Second)}
	if cfg.RateLimitRPS > 0 {
		burst := max(cfg.RateLimitBurst, 1)
		s.limiter = newRateLimiter(cfg.RateLimitRPS, burst, clientIPFunc(cfg.ClientIPHeader))
	}
	return s
}

// setCatalog makes the API live, serving from c.
func (s *server) setCatalog(c *Catalog) {
	var h http.Handler = c.routes()
	s.api.Store(&h)
}

func (s *server) handler() http.Handler {
	var api http.Handler = http.HandlerFunc(s.serveAPI)
	api = s.scans.wrap(api)
	if s.limiter != nil {
		api = s.limiter.wrap(api)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", healthHandler)
	mux.HandleFunc("/ready", s.readyHandler)
	mux.HandleFunc("GET /{$}", rootHandler)
	mux.Handle("/", api)
	return securityHeaders(newCORSPolicy(s.cfg.AllowedOrigins).wrap(mux))
}

func (s *server) serveAPI(w http.ResponseWriter, r *http.Request) {
	h := s.api.Load()
	if h == nil {
		w.Header().Set("Retry-After", "15")
		http.Error(w, "warming up: the catalog is still loading", http.StatusServiceUnavailable)
		return
	}
	(*h).ServeHTTP(w, r)
}

func (s *server) readyHandler(w http.ResponseWriter, r *http.Request) {
	if s.api.Load() == nil {
		http.Error(w, "loading", http.StatusServiceUnavailable)
		return
	}
	w.Write([]byte("ready"))
}

// rootInfo is served at "/" so a visitor opening the bare API URL sees what
// the service is instead of a 404. Static, so it bypasses rate limiting.
var rootInfo = []byte(`{
  "service": "harmony",
  "description": "Music similarity API over 1.14M tracks",
  "frontend": "https://harmony-two-alpha.vercel.app",
  "source": "https://github.com/razinmarediya/Harmony",
  "endpoints": [
    "GET /search?q={text}&limit={n}",
    "GET /track?track_id={track_id}",
    "GET /similar?track_id={track_id}&k={n}",
    "POST /recommend",
    "GET /mood?name={mood}&k={n}",
    "GET /genre-clusters",
    "GET /health",
    "GET /ready"
  ]
}
`)

func rootHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Write(rootInfo)
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok"))
}

// loadCatalogFromConfig fetches the data archive if configured and needed,
// then loads metadata, vectors and the optional cluster/mood files.
func loadCatalogFromConfig(ctx context.Context, cfg config) (*Catalog, error) {
	required := []string{filepath.Base(cfg.FeaturesPath), filepath.Base(cfg.VectorsPath)}
	if err := ensureData(ctx, cfg.Archive, filepath.Dir(cfg.FeaturesPath), required); err != nil {
		return nil, err
	}

	start := time.Now()
	log.Printf("loading catalog from %s...", cfg.FeaturesPath)
	catalog, err := loadCatalog(cfg.FeaturesPath)
	if err != nil {
		return nil, fmt.Errorf("loading catalog: %w", err)
	}
	log.Printf("loading vectors from %s...", cfg.VectorsPath)
	if catalog.vectors, err = loadVectors(cfg.VectorsPath, catalog.len()); err != nil {
		return nil, fmt.Errorf("loading vectors: %w", err)
	}

	if clusters, err := loadClusters(cfg.ClustersPath); err != nil {
		log.Printf("warning: genre clusters unavailable (%v) -- /genre-clusters will return 503", err)
	} else {
		catalog.clusters = clusters
	}
	if norm, err := loadNormalization(cfg.NormalizationPath); err != nil {
		log.Printf("warning: normalization stats unavailable (%v) -- /mood will return 503", err)
	} else {
		catalog.normalization = norm
	}

	// Loading leaves behind decode buffers and builder garbage; collect it
	// and hand the pages back to the OS so steady-state RSS reflects the
	// catalog itself (this matters in a 512 MB container).
	debug.FreeOSMemory()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	log.Printf("loaded %d tracks in %s: %d search workers, %d MiB live heap",
		catalog.len(), time.Since(start).Round(time.Millisecond), runtime.GOMAXPROCS(0), ms.HeapAlloc>>20)
	return catalog, nil
}
