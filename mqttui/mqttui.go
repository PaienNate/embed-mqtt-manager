// Package mqttui embeds an MQTT console into a Go program.
//
// The host registers the UI on its own http.ServeMux under a prefix, injects
// connection presets (or lets the built-in file store hold them) and the
// library owns the broker sessions. Messages are persisted through a tiered
// store modelled on TDengine: a write-ahead log for durability, a bounded
// memtable, immutable columnar blocks with a BRIN-style head index, plus sma
// aggregates and tombstone deletes.
package mqttui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PaienNate/embed-mqtt-manager/mqttui/mqttclient"
	"github.com/PaienNate/embed-mqtt-manager/mqttui/pahov3"
)

// Connection is one broker configuration. Presets injected through Config are
// read-only; entries in the Store can be edited from the UI.
type Connection struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Enabled bool            `json:"enabled"`
	Spec    mqttclient.Spec `json:"spec"`
	// Subscriptions seeds the session's subscription set (handy for presets and
	// demos: the UI shows data right after connecting).
	Subscriptions []mqttclient.TopicFilter `json:"subscriptions,omitempty"`

	// Source is filled by the server: "preset" or "store".
	Source string `json:"source,omitempty"`
}

// Config configures the embedded UI.
type Config struct {
	// Prefix is where the UI is mounted, for example "/mqttui".
	Prefix string
	// Middleware wraps every handler registered under Prefix. This is the only
	// authentication hook; the library ships without login.
	Middleware func(http.Handler) http.Handler
	// Version is shown in the UI.
	Version string

	// Sessions are host injected, read-only connection presets.
	Sessions []Connection
	// Store persists connections created from the UI. nil disables the
	// connection editor (preset-only mode).
	Store Store
	// Factory opens MQTT sessions. nil uses the built-in MQTT 3.1.1 adapter.
	Factory mqttclient.Factory

	// DataDir is the storage root. Empty keeps messages in memory only.
	DataDir string

	HubQueue    int
	ViewerQueue int
	// MaxMessages caps the initial page size and the in-memory tail.
	MaxMessages int
	// MaxPayloadBytes truncates larger payloads before they are stored.
	MaxPayloadBytes int
	// MaxTopicStats caps the per-topic counters kept in memory.
	MaxTopicStats int

	WALSync         WALSyncMode
	WALSyncInterval time.Duration
	WALSegmentBytes int64
	WALRollInterval time.Duration
	WALMaxBytes     int64
	WALMaxAge       time.Duration
	MemTableBytes   int64
	MemTableMaxAge  time.Duration
	BlockMaxRows    int
	BlockMaxBytes   int64
	BlockMinRows    int
	DataGroupBytes  int64
	DataMaxBytes    int64
	DataMaxAge      time.Duration
	DisableSMA      bool
	DisableTomb     bool
	DisableReplay   bool
	CompactInterval time.Duration

	SessionIdleTimeout time.Duration

	ReadOnly       bool
	AllowSubscribe []string
	AllowPublish   []string

	TLSDir          string
	MaxTLSFileBytes int64
	MaxTLSFiles     int
}

// WALSyncMode selects the durability/throughput trade-off of the WAL.
type WALSyncMode string

const (
	// WALSyncInterval flushes and fsyncs in batches (default).
	WALSyncInterval WALSyncMode = "interval"
	// WALSyncNone relies on the OS page cache.
	WALSyncNone WALSyncMode = "none"
	// WALSyncAlways fsyncs after every append.
	WALSyncAlways WALSyncMode = "always"
)

func (m WALSyncMode) storeMode() walSyncMode {
	switch strings.ToLower(string(m)) {
	case "none":
		return walSyncNone
	case "always":
		return walSyncAlways
	default:
		return walSyncInterval
	}
}

const defaultPrefix = "/mqttui"

type server struct {
	cfg     Config
	prefix  string
	factory mqttclient.Factory
	store   Store
	certs   *certStore
	front   fs.FS

	mu       sync.Mutex
	sessions map[string]*managed
	streams  map[string]http.Handler
}

// Handle owns a live mqttui server instance so hosts can mount its HTTP routes
// and gracefully shut down active broker sessions and storage engines on exit.
type Handle struct {
	srv *server
}

// New constructs an embeddable mqttui instance, restoring any persisted
// connections from cfg.Store so they are immediately usable across restarts.
func New(cfg Config) (*Handle, error) {
	s, err := newServer(cfg)
	if err != nil {
		return nil, err
	}
	return &Handle{srv: s}, nil
}

// Register mounts the UI HTTP and SockJS endpoints onto mux.
func (h *Handle) Register(mux *http.ServeMux) error {
	if h == nil || h.srv == nil {
		return errors.New("mqttui: nil handle")
	}
	return h.srv.register(mux)
}

// Close gracefully disconnects all active broker sessions, stops background
// tickers, and flushes/closes every connection's WAL and block store.
func (h *Handle) Close() error {
	if h == nil || h.srv == nil {
		return nil
	}
	h.srv.closeAll()
	return nil
}

// Register mounts the UI on mux and starts nothing else: sessions connect on
// demand from the UI (or from the host calling Connect). Hosts that need
// graceful shutdown should use New(cfg) and call Handle.Close() on exit.
func Register(mux *http.ServeMux, cfg Config) error {
	h, err := New(cfg)
	if err != nil {
		return err
	}
	return h.Register(mux)
}

func newServer(cfg Config) (*server, error) {
	prefix, err := normalizePrefix(cfg.Prefix)
	if err != nil {
		return nil, err
	}
	cfg = withDefaults(cfg)

	s := &server{
		cfg:      cfg,
		prefix:   prefix,
		factory:  cfg.Factory,
		store:    cfg.Store,
		sessions: make(map[string]*managed),
		streams:  make(map[string]http.Handler),
	}
	if s.factory == nil {
		s.factory = pahov3.New()
	}

	sub, err := fs.Sub(distFS, "web/dist")
	if err != nil {
		return nil, fmt.Errorf("mqttui: embedded frontend: %w", err)
	}
	s.front = sub

	certs, err := newCertStore(cfg.TLSDir, cfg.MaxTLSFileBytes, cfg.MaxTLSFiles)
	if err != nil {
		return nil, err
	}
	s.certs = certs

	for _, c := range cfg.Sessions {
		c.Source = SourcePreset
		if err := s.addPreset(c); err != nil {
			return nil, err
		}
	}
	if s.store != nil {
		stored, err := s.store.List(context.Background())
		if err != nil {
			return nil, fmt.Errorf("mqttui: load stored connections: %w", err)
		}
		for _, c := range stored {
			if c.ID == "" {
				continue
			}
			if _, exists := s.sessions[c.ID]; exists {
				continue
			}
			c.Source = SourceStore
			m, err := newManaged(s, c)
			if err != nil {
				return nil, err
			}
			s.sessions[c.ID] = m
		}
	}
	return s, nil
}

func withDefaults(cfg Config) Config {
	if cfg.HubQueue <= 0 {
		cfg.HubQueue = 8192
	}
	if cfg.ViewerQueue <= 0 {
		cfg.ViewerQueue = 512
	}
	if cfg.MaxMessages <= 0 {
		cfg.MaxMessages = 2000
	}
	if cfg.MaxPayloadBytes <= 0 {
		cfg.MaxPayloadBytes = 256 << 10
	}
	if cfg.MaxTopicStats <= 0 {
		cfg.MaxTopicStats = 1000
	}
	if cfg.SessionIdleTimeout == 0 {
		cfg.SessionIdleTimeout = 10 * time.Minute
	}
	if cfg.TLSDir == "" && cfg.DataDir != "" {
		cfg.TLSDir = cfg.DataDir + "/tls"
	}
	if cfg.MaxTLSFileBytes <= 0 {
		cfg.MaxTLSFileBytes = 1 << 20
	}
	if cfg.MaxTLSFiles <= 0 {
		cfg.MaxTLSFiles = 50
	}
	return cfg
}

func normalizePrefix(prefix string) (string, error) {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return defaultPrefix, nil
	}
	if !strings.HasPrefix(prefix, "/") {
		prefix = "/" + prefix
	}
	prefix = strings.TrimRight(prefix, "/")
	if prefix == "" {
		return "", errors.New(`mqttui: Register: prefix "/" would mount the UI at the mux root`)
	}
	return prefix, nil
}

// addPreset registers a host injected connection.
func (s *server) addPreset(c Connection) error {
	if c.ID == "" {
		return errors.New("mqttui: preset connection needs an ID")
	}
	if _, ok := s.sessions[c.ID]; ok {
		return fmt.Errorf("mqttui: duplicate connection ID %q", c.ID)
	}
	m, err := newManaged(s, c)
	if err != nil {
		return err
	}
	s.sessions[c.ID] = m
	return nil
}

func (s *server) register(mux *http.ServeMux) error {
	p := s.prefix
	mux.Handle("GET "+p+"/api/connections", s.wrap(http.HandlerFunc(s.handleListConnections)))
	mux.Handle("POST "+p+"/api/connections", s.wrap(http.HandlerFunc(s.handleCreateConnection)))
	mux.Handle("POST "+p+"/api/connections/test", s.wrap(http.HandlerFunc(s.handleTestConnection)))
	mux.Handle("GET "+p+"/api/connections/", s.wrap(http.HandlerFunc(s.handleConnectionByID)))
	mux.Handle("PUT "+p+"/api/connections/", s.wrap(http.HandlerFunc(s.handleConnectionByID)))
	mux.Handle("DELETE "+p+"/api/connections/", s.wrap(http.HandlerFunc(s.handleConnectionByID)))

	mux.Handle("GET "+p+"/api/tls/certs", s.wrap(http.HandlerFunc(s.handleListCerts)))
	mux.Handle("POST "+p+"/api/tls/certs", s.wrap(http.HandlerFunc(s.handleUploadCert)))
	mux.Handle("GET "+p+"/api/tls/certs/", s.wrap(http.HandlerFunc(s.handleCertByID)))
	mux.Handle("DELETE "+p+"/api/tls/certs/", s.wrap(http.HandlerFunc(s.handleCertByID)))

	// Everything MQTT-session related shares one subtree so the SockJS handler
	// can be created lazily for connections added at runtime.
	mux.Handle(p+"/api/mqtt/", s.wrap(http.HandlerFunc(s.handleMQTT)))
	mux.Handle("GET "+p+"/api/version", s.wrap(http.HandlerFunc(s.handleVersion)))
	mux.Handle(p+"/", s.wrap(http.HandlerFunc(s.handleFrontend)))
	return nil
}

func (s *server) wrap(h http.Handler) http.Handler {
	if s.cfg.Middleware != nil {
		return s.cfg.Middleware(h)
	}
	return h
}

func (s *server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"version": s.cfg.Version, "prefix": s.prefix})
}

// session returns a managed connection by id, lazily hydrating store-backed
// entries if they were added externally after startup.
func (s *server) session(id string) (*managed, bool) {
	s.mu.Lock()
	m, ok := s.sessions[id]
	s.mu.Unlock()
	if ok {
		return m, true
	}
	if s.store == nil {
		return nil, false
	}
	c, err := s.store.Get(context.Background(), id)
	if err != nil {
		return nil, false
	}
	c.Source = SourceStore
	created, err := newManaged(s, c)
	if err != nil {
		return nil, false
	}
	s.mu.Lock()
	if existing, dup := s.sessions[id]; dup {
		s.mu.Unlock()
		created.shutdown()
		return existing, true
	}
	s.sessions[id] = created
	s.mu.Unlock()
	return created, true
}

// removeSession drops a store-backed connection and its cached SockJS handler
// from the registry and shuts down its session and storage engine.
func (s *server) removeSession(id string) {
	s.mu.Lock()
	m := s.sessions[id]
	delete(s.sessions, id)
	delete(s.streams, id)
	s.mu.Unlock()
	if m != nil {
		m.shutdown()
	}
}

func (s *server) closeAll() {
	s.mu.Lock()
	list := make([]*managed, 0, len(s.sessions))
	for _, m := range s.sessions {
		list = append(list, m)
	}
	s.sessions = make(map[string]*managed)
	s.streams = make(map[string]http.Handler)
	s.mu.Unlock()
	for _, m := range list {
		m.shutdown()
	}
}

// handleFrontend serves the embedded SPA with the API base injected.
func (s *server) handleFrontend(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, s.prefix)
	name = strings.TrimPrefix(name, "/")
	if name == "" {
		name = "index.html"
	}
	if _, err := fs.Stat(s.front, name); err != nil {
		name = "index.html" // SPA history route
	}
	if name != "index.html" {
		http.ServeFileFS(w, r, s.front, name)
		return
	}
	data, err := fs.ReadFile(s.front, "index.html")
	if err != nil {
		http.Error(w, "mqttui: frontend index not found", http.StatusInternalServerError)
		return
	}
	script := `<script>window.__MQTTUI__={apiBase:"` + s.prefix + `/api",version:` + strconv.Quote(s.cfg.Version) +
		`,readOnly:` + strconv.FormatBool(s.cfg.ReadOnly) +
		`,storeEnabled:` + strconv.FormatBool(s.store != nil) + `}</script>`
	html := strings.Replace(string(data), "</head>", script+"</head>", 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(html))
}

// sanitizeID rejects path traversal in connection IDs coming from a URL.
func sanitizeID(id string) (string, bool) {
	if id == "" || id == "." || id == ".." {
		return "", false
	}
	if strings.ContainsAny(id, `/\`) {
		return "", false
	}
	if path.Clean(id) != id {
		return "", false
	}
	return id, true
}
