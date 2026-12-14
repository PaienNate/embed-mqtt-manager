package mqttui

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/PaienNate/embed-mqtt-manager/mqttui/mqttclient"
)

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func requireMethod(w http.ResponseWriter, r *http.Request, method string, fn func()) {
	if r.Method != method {
		w.Header().Set("Allow", method)
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	fn()
}

func decodeJSON(r *http.Request, dst any) error {
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		return errors.New("request body must be application/json")
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func queryInt64(r *http.Request, name string) int64 {
	n, err := strconv.ParseInt(r.URL.Query().Get(name), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

func queryUint64(r *http.Request, name string) uint64 {
	n, err := strconv.ParseUint(r.URL.Query().Get(name), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

func queryInt(r *http.Request, name string, def, max int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil || n <= 0 {
		return def
	}
	if max > 0 && n > max {
		return max
	}
	return n
}

func newConnectionID() string {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("conn-%d", time.Now().UnixNano())
	}
	return "conn-" + hex.EncodeToString(buf[:])
}

// ---------------------------------------------------------------------------
// connection DTOs
// ---------------------------------------------------------------------------

type tlsDTO struct {
	CAID               string   `json:"caId,omitempty"`
	CertID             string   `json:"certId,omitempty"`
	KeyID              string   `json:"keyId,omitempty"`
	InsecureSkipVerify bool     `json:"insecureSkipVerify,omitempty"`
	ServerName         string   `json:"serverName,omitempty"`
	ALPN               []string `json:"alpn,omitempty"`
}

type connectionDTO struct {
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	Enabled       bool             `json:"enabled"`
	Source        string           `json:"source"`
	Broker        string           `json:"broker"`
	ClientID      string           `json:"clientId,omitempty"`
	Username      string           `json:"username,omitempty"`
	HasPassword   bool             `json:"hasPassword"`
	KeepAliveSec  int              `json:"keepAliveSeconds,omitempty"`
	TimeoutSec    int              `json:"connectTimeoutSeconds,omitempty"`
	CleanSession  bool             `json:"cleanSession"`
	AutoReconnect bool             `json:"autoReconnect"`
	ReconnectSec  int              `json:"reconnectPeriodSeconds,omitempty"`
	TLS           *tlsDTO          `json:"tls,omitempty"`
	Will          *mqttclient.Will `json:"will,omitempty"`
	State         string           `json:"state"`
	Subscriptions int              `json:"subscriptions"`
	Received      uint64           `json:"received"`
	LastError     string           `json:"lastError,omitempty"`
}

func toDTOFromManaged(m *managed) connectionDTO {
	state, lastErr := m.stateSnapshot()
	conn := m.connSnapshot()
	spec := conn.Spec
	dto := connectionDTO{
		ID:            conn.ID,
		Name:          conn.Name,
		Enabled:       conn.Enabled,
		Source:        conn.Source,
		Broker:        spec.Broker,
		ClientID:      spec.ClientID,
		Username:      spec.Username,
		HasPassword:   spec.Password != "",
		KeepAliveSec:  int(spec.KeepAlive / time.Second),
		TimeoutSec:    int(spec.ConnectTimeout / time.Second),
		CleanSession:  spec.CleanSession,
		AutoReconnect: spec.AutoReconnect,
		ReconnectSec:  int(spec.ReconnectPeriod / time.Second),
		Will:          spec.Will,
		State:         state,
		Subscriptions: len(m.Subscriptions()),
		Received:      m.received.Load(),
		LastError:     lastErr,
	}
	if spec.TLS != nil {
		dto.TLS = &tlsDTO{
			CAID:               spec.TLS.CAID,
			CertID:             spec.TLS.CertID,
			KeyID:              spec.TLS.KeyID,
			InsecureSkipVerify: spec.TLS.InsecureSkipVerify,
			ServerName:         spec.TLS.ServerName,
			ALPN:               spec.TLS.ALPN,
		}
	}
	return dto
}

func (s *server) allConnections(ctx context.Context) []Connection {
	s.mu.Lock()
	out := make([]Connection, 0, len(s.sessions))
	seen := make(map[string]struct{}, len(s.sessions))
	for _, m := range s.sessions {
		c := m.connSnapshot()
		out = append(out, c)
		seen[c.ID] = struct{}{}
	}
	s.mu.Unlock()
	if s.store != nil {
		stored, err := s.store.List(ctx)
		if err == nil {
			for _, c := range stored {
				if _, ok := seen[c.ID]; ok {
					continue
				}
				out = append(out, c)
			}
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// connections
// ---------------------------------------------------------------------------

func (s *server) handleListConnections(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	out := make([]connectionDTO, 0, len(s.sessions))
	seen := make(map[string]struct{}, len(s.sessions))
	for _, m := range s.sessions {
		dto := toDTOFromManaged(m)
		out = append(out, dto)
		seen[dto.ID] = struct{}{}
	}
	s.mu.Unlock()

	if s.store != nil {
		stored, err := s.store.List(context.Background())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		for _, c := range stored {
			if _, ok := seen[c.ID]; ok {
				continue
			}
			out = append(out, connectionDTO{
				ID:            c.ID,
				Name:          c.Name,
				Enabled:       c.Enabled,
				Source:        SourceStore,
				Broker:        c.Spec.Broker,
				ClientID:      c.Spec.ClientID,
				Username:      c.Spec.Username,
				HasPassword:   c.Spec.Password != "",
				KeepAliveSec:  int(c.Spec.KeepAlive / time.Second),
				TimeoutSec:    int(c.Spec.ConnectTimeout / time.Second),
				CleanSession:  c.Spec.CleanSession,
				AutoReconnect: c.Spec.AutoReconnect,
				ReconnectSec:  int(c.Spec.ReconnectPeriod / time.Second),
				State:         StateIdle,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	writeJSON(w, http.StatusOK, map[string]any{"connections": out})
}

type connectionRequest struct {
	ID                     string           `json:"id,omitempty"`
	Name                   string           `json:"name"`
	Enabled                *bool            `json:"enabled"`
	Broker                 string           `json:"broker"`
	ClientID               string           `json:"clientId"`
	ClientIDWithTime       bool             `json:"clientIdWithTime"`
	Username               string           `json:"username"`
	Password               *string          `json:"password"`
	KeepAliveSeconds       int              `json:"keepAliveSeconds"`
	ConnectTimeoutSeconds  int              `json:"connectTimeoutSeconds"`
	CleanSession           *bool            `json:"cleanSession"`
	AutoReconnect          *bool            `json:"autoReconnect"`
	ReconnectPeriodSeconds int              `json:"reconnectPeriodSeconds"`
	TLS                    *tlsDTO          `json:"tls"`
	Will                   *mqttclient.Will `json:"will"`
}

func (req connectionRequest) spec(base mqttclient.Spec) mqttclient.Spec {
	spec := base
	spec.Kind = mqttclient.Kind311
	spec.Broker = strings.TrimSpace(req.Broker)
	spec.ClientID = req.ClientID
	spec.ClientIDWithTime = req.ClientIDWithTime
	spec.Username = req.Username
	if req.Password != nil {
		spec.Password = *req.Password
	}
	spec.KeepAlive = time.Duration(req.KeepAliveSeconds) * time.Second
	spec.ConnectTimeout = time.Duration(req.ConnectTimeoutSeconds) * time.Second
	if req.CleanSession != nil {
		spec.CleanSession = *req.CleanSession
	}
	if req.AutoReconnect != nil {
		spec.AutoReconnect = *req.AutoReconnect
	}
	spec.ReconnectPeriod = time.Duration(req.ReconnectPeriodSeconds) * time.Second
	spec.Will = req.Will
	if req.TLS != nil {
		spec.TLS = &mqttclient.TLSSpec{
			CAID:               req.TLS.CAID,
			CertID:             req.TLS.CertID,
			KeyID:              req.TLS.KeyID,
			InsecureSkipVerify: req.TLS.InsecureSkipVerify,
			ServerName:         req.TLS.ServerName,
			ALPN:               req.TLS.ALPN,
		}
	} else {
		spec.TLS = nil
	}
	return spec
}

func (s *server) handleCreateConnection(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusForbidden, "connection store is disabled")
		return
	}
	var req connectionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Broker) == "" {
		writeError(w, http.StatusBadRequest, "name and broker are required")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	spec := req.spec(mqttclient.Spec{CleanSession: true, AutoReconnect: true})
	if err := s.resolveTLSSpec(&spec); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	conn := Connection{ID: newConnectionID(), Name: req.Name, Enabled: enabled, Spec: spec, Source: SourceStore}
	if err := s.store.Put(r.Context(), conn); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	m, err := newManaged(s, conn)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.mu.Lock()
	s.sessions[conn.ID] = m
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, toDTOFromManaged(m))
}

func (s *server) handleConnectionByID(w http.ResponseWriter, r *http.Request) {
	id, ok := sanitizeID(strings.TrimPrefix(r.URL.Path, s.prefix+"/api/connections/"))
	if !ok {
		writeError(w, http.StatusNotFound, "unknown connection")
		return
	}
	m, ok := s.session(id)
	if !ok {
		writeError(w, http.StatusNotFound, "unknown connection")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, toDTOFromManaged(m))
	case http.MethodPut:
		s.handleUpdateConnection(w, r, m)
	case http.MethodDelete:
		s.handleDeleteConnection(w, r, m)
	}
}

func (s *server) handleUpdateConnection(w http.ResponseWriter, r *http.Request, m *managed) {
	cur := m.connSnapshot()
	if cur.Source != SourceStore || s.store == nil {
		writeError(w, http.StatusForbidden, "preset connections are read-only")
		return
	}
	var req connectionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	spec := req.spec(cur.Spec)
	if req.Password == nil {
		spec.Password = cur.Spec.Password
	}
	if err := s.resolveTLSSpec(&spec); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	enabled := cur.Enabled
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	name := req.Name
	if name == "" {
		name = cur.Name
	}
	conn := cur
	conn.Name = name
	conn.Enabled = enabled
	conn.Spec = spec
	if err := s.store.Put(r.Context(), conn); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	m.mu.Lock()
	m.conn = conn
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, toDTOFromManaged(m))
}

func (s *server) handleDeleteConnection(w http.ResponseWriter, _ *http.Request, m *managed) {
	cur := m.connSnapshot()
	if cur.Source != SourceStore || s.store == nil {
		writeError(w, http.StatusForbidden, "preset connections are read-only")
		return
	}
	if err := s.store.Delete(context.Background(), cur.ID); err != nil && !errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.removeSession(cur.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *server) handleTestConnection(w http.ResponseWriter, r *http.Request) {
	var req connectionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	base := mqttclient.Spec{CleanSession: true, AutoReconnect: false}
	if id, ok := sanitizeID(strings.TrimSpace(req.ID)); ok {
		if existing, found := s.session(id); found {
			base.Password = existing.connSnapshot().Spec.Password
		}
	}
	spec := req.spec(base)
	spec.AutoReconnect = false
	if err := s.resolveTLSSpec(&spec); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if spec.Broker == "" {
		writeError(w, http.StatusBadRequest, "broker is required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	sess, err := s.factory.Open(spec, mqttclient.Callbacks{})
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	defer func() { _ = sess.Close() }()
	if err := sess.Connect(ctx); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------------------------------------------------------------------------
// certificates
// ---------------------------------------------------------------------------

func (s *server) handleListCerts(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"certs":   s.certs.list(),
		"enabled": s.certs.enabled(),
	})
}

type certUploadRequest struct {
	Kind     string `json:"kind"`
	Filename string `json:"filename"`
	Content  string `json:"content"` // base64 (or a PEM string for convenience)
}

func (s *server) handleUploadCert(w http.ResponseWriter, r *http.Request) {
	if !s.certs.enabled() {
		writeError(w, http.StatusForbidden, "certificate upload is disabled")
		return
	}
	var (
		kind     string
		filename string
		content  []byte
		err      error
	)
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		kind = r.FormValue("kind")
		file, header, ferr := r.FormFile("file")
		if ferr != nil {
			writeError(w, http.StatusBadRequest, "multipart field 'file' is required")
			return
		}
		defer file.Close()
		filename = header.Filename
		content, err = io.ReadAll(io.LimitReader(file, s.cfg.MaxTLSFileBytes+1))
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	} else {
		var req certUploadRequest
		if err := decodeJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		kind, filename = req.Kind, req.Filename
		if strings.Contains(req.Content, "-----BEGIN") {
			content = []byte(req.Content)
		} else {
			content, err = base64.StdEncoding.DecodeString(req.Content)
			if err != nil {
				writeError(w, http.StatusBadRequest, "content must be base64 or PEM")
				return
			}
		}
	}
	meta, err := s.certs.add(kind, filename, content)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, meta)
}

func (s *server) handleCertByID(w http.ResponseWriter, r *http.Request) {
	id, ok := sanitizeID(strings.TrimPrefix(r.URL.Path, s.prefix+"/api/tls/certs/"))
	if !ok {
		writeError(w, http.StatusNotFound, "unknown certificate")
		return
	}
	switch r.Method {
	case http.MethodGet:
		meta, _, found := s.certs.resolve(id)
		if !found {
			writeError(w, http.StatusNotFound, "unknown certificate")
			return
		}
		writeJSON(w, http.StatusOK, meta)
	case http.MethodDelete:
		refs := s.certs.referencedBy(id, s.allConnections(r.Context()))
		if len(refs) > 0 {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":       "certificate is used by a connection",
				"connections": refs,
			})
			return
		}
		if err := s.certs.remove(id); err != nil {
			if errors.Is(err, ErrNotFound) {
				writeError(w, http.StatusNotFound, "unknown certificate")
				return
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
	}
}

// ---------------------------------------------------------------------------
// MQTT session endpoints
// ---------------------------------------------------------------------------

func (s *server) handleConnect(w http.ResponseWriter, r *http.Request, m *managed) {
	var overrides connectOverrides
	if r.ContentLength > 0 {
		if err := decodeJSON(r, &overrides); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := m.Connect(ctx, &overrides); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error(), "status": m.Status()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": m.Status()})
}

func (s *server) handleDisconnect(w http.ResponseWriter, r *http.Request, m *managed) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := m.Disconnect(ctx); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": m.Status()})
}

type topicsRequest struct {
	Topics []mqttclient.TopicFilter `json:"topics"`
}

func (s *server) handleSubscribe(w http.ResponseWriter, r *http.Request, m *managed) {
	var req topicsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := m.Subscribe(ctx, req.Topics); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subscriptions": m.Subscriptions()})
}

func (s *server) handleUnsubscribe(w http.ResponseWriter, r *http.Request, m *managed) {
	var req struct {
		Topics []string `json:"topics"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := m.Unsubscribe(ctx, req.Topics); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subscriptions": m.Subscriptions()})
}

type publishRequest struct {
	Topic    string `json:"topic"`
	Payload  string `json:"payload"`
	Encoding string `json:"encoding"` // "utf8" (default) or "base64"
	QoS      byte   `json:"qos"`
	Retain   bool   `json:"retain"`
}

func (s *server) handlePublish(w http.ResponseWriter, r *http.Request, m *managed) {
	var req publishRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	payload := []byte(req.Payload)
	if strings.EqualFold(req.Encoding, "base64") {
		decoded, err := base64.StdEncoding.DecodeString(req.Payload)
		if err != nil {
			writeError(w, http.StatusBadRequest, "payload is not valid base64")
			return
		}
		payload = decoded
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := m.Publish(ctx, req.Topic, payload, req.QoS, req.Retain); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *server) handleMessages(w http.ResponseWriter, r *http.Request, m *managed) {
	if r.Method == http.MethodDelete {
		if seq := queryUint64(r, "seq"); seq > 0 {
			if err := m.DeleteMessage(seq); err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
			return
		}
		var all bool
		if r.URL.Query().Get("all") == "1" {
			all = true
		}
		from, to := queryInt64(r, "from"), queryInt64(r, "to")
		if !all && from == 0 && to == 0 {
			writeError(w, http.StatusBadRequest, "from/to or all=1 is required")
			return
		}
		if err := m.DeleteMessages(from, to, all); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
		return
	}
	before := queryUint64(r, "before")
	after := queryUint64(r, "after")
	from := queryInt64(r, "from")
	to := queryInt64(r, "to")
	limit := queryInt(r, "limit", 200, 500)
	offset := queryInt(r, "offset", 0, 0)

	entries := m.Messages(before, after, from, to, limit, offset)
	out := make([]messageDTO, len(entries))
	for i, e := range entries {
		out[i] = toDTO(e)
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": out})
}

func (s *server) handleSearch(w http.ResponseWriter, r *http.Request, m *managed) {
	entries := m.Search(
		queryInt64(r, "from"),
		queryInt64(r, "to"),
		r.URL.Query().Get("topic"),
		r.URL.Query().Get("payload"),
		queryInt(r, "limit", 200, 500),
	)
	out := make([]messageDTO, len(entries))
	for i, e := range entries {
		out[i] = toDTO(e)
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": out})
}

func (s *server) handleExport(w http.ResponseWriter, r *http.Request, m *managed) {
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", `attachment; filename="messages.ndjson"`)
	_, err := m.Export(w, queryInt64(r, "from"), queryInt64(r, "to"))
	if err != nil {
		// Headers are already sent; log through the status endpoint instead.
		m.markStorageError(err)
	}
}
