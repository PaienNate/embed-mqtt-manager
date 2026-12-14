package mqttui

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/igm/sockjs-go/sockjs"
)

// handleMQTT dispatches everything under {prefix}/api/mqtt/. Connections can be
// created at runtime, so the SockJS handler for each connection is built
// lazily and cached instead of being registered at startup.
func (s *server) handleMQTT(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, s.prefix+"/api/mqtt/")
	if rest == r.URL.Path || rest == "" {
		writeError(w, http.StatusNotFound, "unknown endpoint")
		return
	}
	parts := strings.SplitN(rest, "/", 2)
	id, ok := sanitizeID(parts[0])
	if !ok {
		writeError(w, http.StatusNotFound, "unknown connection")
		return
	}
	m, ok := s.session(id)
	if !ok || !m.connSnapshot().Enabled {
		writeError(w, http.StatusNotFound, "unknown connection")
		return
	}
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}

	// SockJS appends /{server}/{session}/{transport} to the configured prefix,
	// so match the stream subtree by prefix instead of the exact word.
	if action == "stream" || strings.HasPrefix(action, "stream/") {
		s.streamHandler(id, m).ServeHTTP(w, r)
		return
	}

	switch action {
	case "stream":
		s.streamHandler(id, m).ServeHTTP(w, r)
	case "status":
		requireMethod(w, r, http.MethodGet, func() { writeJSON(w, http.StatusOK, m.Status()) })
	case "connect":
		requireMethod(w, r, http.MethodPost, func() { s.handleConnect(w, r, m) })
	case "disconnect":
		requireMethod(w, r, http.MethodPost, func() { s.handleDisconnect(w, r, m) })
	case "subscribe":
		requireMethod(w, r, http.MethodPost, func() { s.handleSubscribe(w, r, m) })
	case "unsubscribe":
		requireMethod(w, r, http.MethodPost, func() { s.handleUnsubscribe(w, r, m) })
	case "publish":
		requireMethod(w, r, http.MethodPost, func() { s.handlePublish(w, r, m) })
	case "messages":
		s.handleMessages(w, r, m)
	case "messages/search":
		requireMethod(w, r, http.MethodGet, func() { s.handleSearch(w, r, m) })
	case "messages/export":
		requireMethod(w, r, http.MethodGet, func() { s.handleExport(w, r, m) })
	case "stats":
		requireMethod(w, r, http.MethodGet, func() { writeJSON(w, http.StatusOK, m.Status()) })
	default:
		writeError(w, http.StatusNotFound, "unknown endpoint")
	}
}

func (s *server) streamHandler(id string, m *managed) http.Handler {
	s.mu.Lock()
	defer s.mu.Unlock()
	if h, ok := s.streams[id]; ok {
		return h
	}
	prefix := s.prefix + "/api/mqtt/" + id + "/stream"
	h := sockjs.NewHandler(prefix, sockjs.DefaultOptions, func(sess sockjs.Session) {
		s.runViewer(m, sess)
	})
	if s.streams == nil {
		s.streams = make(map[string]http.Handler)
	}
	s.streams[id] = h
	return h
}

// runViewer streams status/message/stats frames to one SockJS session.
func (s *server) runViewer(m *managed, sess sockjs.Session) {
	v := newViewer(s.cfg.ViewerQueue)
	m.addViewer(v)
	defer m.removeViewer(v)

	sample := 1
	var topics []string
	if req := sess.Request(); req != nil {
		q := req.URL.Query()
		if n, err := strconv.Atoi(q.Get("sample")); err == nil && n > 1 {
			sample = n
		}
		if raw := q.Get("topics"); raw != "" {
			topics = strings.Split(raw, ",")
		}
	}
	counter := 0

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, err := sess.Recv(); err != nil {
				return
			}
		}
	}()

	for {
		select {
		case <-done:
			return
		case <-m.stop:
			_ = sess.Close(1000, "connection closed")
			return
		case frame := <-v.ch:
			counter++
			if !passFrame(frame, sample, counter, topics) {
				continue
			}
			if err := sess.Send(string(frame)); err != nil {
				return
			}
		}
	}
}

// passFrame applies the per-viewer sampling rate and topic filter. Status and
// stats frames always pass: the UI needs them to render throughput even when
// the message stream is sampled.
func passFrame(frame []byte, sample, counter int, topics []string) bool {
	var probe struct {
		Type    string `json:"type"`
		Message *struct {
			Topic string `json:"topic"`
		} `json:"message"`
	}
	if err := json.Unmarshal(frame, &probe); err != nil {
		return true
	}
	if probe.Type != "message" {
		return true
	}
	if sample > 1 && counter%sample != 0 {
		return false
	}
	if len(topics) == 0 || probe.Message == nil {
		return true
	}
	for _, pattern := range topics {
		if pattern == "" {
			continue
		}
		if matchTopicPattern(pattern, probe.Message.Topic) {
			return true
		}
	}
	return false
}
