package mqttui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/PaienNate/embed-mqtt-manager/mqttui/mqttclient"
)

// Connection states reported to the UI.
const (
	StateIdle         = "idle"
	StateConnecting   = "connecting"
	StateConnected    = "connected"
	StateReconnecting = "reconnecting"
	StateDisconnected = "disconnected"
	StateError        = "error"
)

// viewer is one SockJS subscriber. Frames are buffered; when the buffer is full
// the oldest frame is dropped and counted, never blocking the hub.
type viewer struct {
	ch      chan []byte
	mu      sync.Mutex
	dropped uint64
}

func newViewer(size int) *viewer {
	if size <= 0 {
		size = 512
	}
	return &viewer{ch: make(chan []byte, size)}
}

func (v *viewer) push(frame []byte) {
	select {
	case v.ch <- frame:
		return
	default:
	}
	// Drop the oldest frame to make room for the newest.
	select {
	case <-v.ch:
		v.mu.Lock()
		v.dropped++
		v.mu.Unlock()
	default:
	}
	select {
	case v.ch <- frame:
	default:
	}
}

func (v *viewer) droppedCount() uint64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.dropped
}

// managed owns one broker session plus its storage and viewers.
type managed struct {
	srv  *server
	conn Connection

	mu               sync.Mutex
	state            string
	lastErr          string
	disableAutoResub bool
	sess             mqttclient.Session
	subs             map[string]byte
	order            []mqttclient.TopicFilter
	idle             *time.Timer
	connectedAt      time.Time

	queue chan mqttclient.Message
	store *msgStore

	vmu     sync.Mutex
	viewers map[*viewer]struct{}

	ring   []Entry
	ringMu sync.Mutex

	received    atomic.Uint64
	bytesIn     atomic.Uint64
	dropped     atomic.Uint64
	seqFallback atomic.Uint64

	stop     chan struct{}
	stopOnce sync.Once
}

func newManaged(s *server, conn Connection) (*managed, error) {
	m := &managed{
		srv:     s,
		conn:    conn,
		state:   StateIdle,
		subs:    make(map[string]byte),
		queue:   make(chan mqttclient.Message, s.cfg.HubQueue),
		viewers: make(map[*viewer]struct{}),
		stop:    make(chan struct{}),
	}
	for _, f := range conn.Subscriptions {
		if f.Topic == "" {
			continue
		}
		if _, ok := m.subs[f.Topic]; !ok {
			m.order = append(m.order, f)
		}
		m.subs[f.Topic] = f.QoS
	}
	if s.cfg.DataDir != "" {
		dir := s.cfg.DataDir + "/" + sanitizeDirName(conn.ID)
		st, err := openStore(dir, s.storeConfig())
		if err != nil {
			return nil, fmt.Errorf("mqttui: open store for %q: %w", conn.ID, err)
		}
		m.store = st
	}
	go m.run()
	return m, nil
}

func sanitizeDirName(id string) string {
	id = strings.TrimSpace(id)
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	out := b.String()
	if out == "" || out == "." || out == ".." {
		return "conn"
	}
	return out
}

func (s *server) storeConfig() storeConfig {
	c := defaultStoreConfig()
	c.WALSync = s.cfg.WALSync.storeMode()
	if s.cfg.WALSyncInterval > 0 {
		c.WALSyncInterval = s.cfg.WALSyncInterval
	}
	if s.cfg.WALSegmentBytes > 0 {
		c.WALSegmentBytes = s.cfg.WALSegmentBytes
	}
	if s.cfg.WALRollInterval > 0 {
		c.WALRollInterval = s.cfg.WALRollInterval
	}
	if s.cfg.WALMaxBytes > 0 {
		c.WALMaxBytes = s.cfg.WALMaxBytes
	}
	if s.cfg.WALMaxAge > 0 {
		c.WALMaxAge = s.cfg.WALMaxAge
	}
	if s.cfg.MemTableBytes > 0 {
		c.MemTableBytes = s.cfg.MemTableBytes
	}
	if s.cfg.MemTableMaxAge > 0 {
		c.MemTableMaxAge = s.cfg.MemTableMaxAge
	}
	if s.cfg.BlockMaxRows > 0 {
		c.BlockMaxRows = s.cfg.BlockMaxRows
	}
	if s.cfg.BlockMaxBytes > 0 {
		c.BlockMaxBytes = s.cfg.BlockMaxBytes
	}
	if s.cfg.BlockMinRows > 0 {
		c.BlockMinRows = s.cfg.BlockMinRows
	}
	if s.cfg.DataGroupBytes > 0 {
		c.DataGroupBytes = s.cfg.DataGroupBytes
	}
	if s.cfg.DataMaxBytes > 0 {
		c.DataMaxBytes = s.cfg.DataMaxBytes
	}
	if s.cfg.DataMaxAge > 0 {
		c.DataMaxAge = s.cfg.DataMaxAge
	}
	if s.cfg.CompactInterval > 0 {
		c.CompactInterval = s.cfg.CompactInterval
	}
	c.SMAEnabled = !s.cfg.DisableSMA
	c.TombEnabled = !s.cfg.DisableTomb
	c.ReplayOnStart = !s.cfg.DisableReplay
	return c
}

// run is the single writer/owner of storage and viewer fanout.
func (m *managed) run() {
	tick := time.NewTicker(500 * time.Millisecond)
	stats := time.NewTicker(time.Second)
	defer tick.Stop()
	defer stats.Stop()
	for {
		select {
		case <-m.stop:
			return
		case msg := <-m.queue:
			m.handle(msg)
		case now := <-tick.C:
			if m.store != nil {
				if err := m.store.Tick(now); err != nil {
					m.markStorageError(err)
				}
			}
		case <-stats.C:
			m.broadcastStats()
		}
	}
}

func (m *managed) markStorageError(err error) {
	if err == nil {
		return
	}
	m.mu.Lock()
	m.lastErr = "storage: " + err.Error()
	m.mu.Unlock()
	m.broadcastStatus()
}

func (m *managed) handle(msg mqttclient.Message) {
	payload := msg.Payload
	truncated := false
	if max := m.srv.cfg.MaxPayloadBytes; max > 0 && len(payload) > max {
		payload = payload[:max]
		truncated = true
	}
	ts := msg.ReceivedAt
	if ts.IsZero() {
		ts = time.Now()
	}
	entry := Entry{
		Seq:       m.seqFallback.Add(1),
		Ts:        ts.UnixNano(),
		Topic:     msg.Topic,
		Payload:   payload,
		QoS:       msg.QoS,
		Retain:    msg.Retain,
		Dup:       msg.Dup,
		Truncated: truncated,
		Out:       msg.Out,
	}
	if m.store != nil {
		stored, err := m.store.AppendWithDir(msg.Topic, payload, msg.QoS, msg.Retain, msg.Dup, ts, truncated, msg.Out)
		if err != nil {
			m.markStorageError(err)
		} else {
			entry.Seq = stored.Seq
			// Keep the fallback counter ahead so a future store-less period
			// cannot reuse sequence numbers.
			for {
				cur := m.seqFallback.Load()
				if cur >= stored.Seq {
					break
				}
				if m.seqFallback.CompareAndSwap(cur, stored.Seq) {
					break
				}
			}
		}
	}

	if !msg.Out {
		m.received.Add(1)
		m.bytesIn.Add(uint64(len(payload)))
	}
	m.pushRing(entry)

	frame, err := json.Marshal(struct {
		Type string     `json:"type"`
		Msg  messageDTO `json:"message"`
	}{Type: "message", Msg: toDTO(entry)})
	if err == nil {
		m.fanout(frame)
	}
}

func (m *managed) pushRing(e Entry) {
	m.ringMu.Lock()
	defer m.ringMu.Unlock()
	m.ring = append(m.ring, e)
	if excess := len(m.ring) - m.srv.cfg.MaxMessages; excess > 0 {
		m.ring = append(m.ring[:0], m.ring[excess:]...)
	}
}

func (m *managed) ringSnapshot() []Entry {
	m.ringMu.Lock()
	defer m.ringMu.Unlock()
	out := make([]Entry, len(m.ring))
	copy(out, m.ring)
	return out
}

func (m *managed) enqueue(msg mqttclient.Message) {
	select {
	case m.queue <- msg:
	default:
		m.dropped.Add(1)
	}
}

func (m *managed) fanout(frame []byte) {
	m.vmu.Lock()
	viewers := make([]*viewer, 0, len(m.viewers))
	for v := range m.viewers {
		viewers = append(viewers, v)
	}
	m.vmu.Unlock()
	for _, v := range viewers {
		v.push(frame)
	}
}

func (m *managed) addViewer(v *viewer) {
	m.vmu.Lock()
	m.viewers[v] = struct{}{}
	m.vmu.Unlock()
	m.cancelIdle()
	m.sendStatus(v)
}

func (m *managed) removeViewer(v *viewer) {
	m.vmu.Lock()
	delete(m.viewers, v)
	empty := len(m.viewers) == 0
	m.vmu.Unlock()
	if empty {
		m.scheduleIdle()
	}
}

func (m *managed) viewerCount() int {
	m.vmu.Lock()
	defer m.vmu.Unlock()
	return len(m.viewers)
}

func (m *managed) scheduleIdle() {
	timeout := m.srv.cfg.SessionIdleTimeout
	if timeout <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.idle != nil {
		m.idle.Stop()
	}
	m.idle = time.AfterFunc(timeout, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if m.viewerCount() == 0 {
			_ = m.Disconnect(ctx)
		}
	})
}

func (m *managed) cancelIdle() {
	m.mu.Lock()
	if m.idle != nil {
		m.idle.Stop()
		m.idle = nil
	}
	m.mu.Unlock()
}

// Connect opens the broker session. Overrides replace selected spec fields for
// this connection attempt only (they are not persisted).
func (m *managed) Connect(ctx context.Context, overrides *connectOverrides) error {
	m.mu.Lock()
	if m.state == StateConnected || m.state == StateConnecting {
		m.mu.Unlock()
		return nil
	}
	spec := m.conn.Spec
	if overrides != nil {
		overrides.apply(&spec)
	}
	m.mu.Unlock()

	if err := m.srv.resolveTLSSpec(&spec); err != nil {
		m.setState(StateError, err.Error())
		return err
	}
	if strings.TrimSpace(spec.Broker) == "" {
		err := errors.New("mqttui: broker address is required")
		m.setState(StateError, err.Error())
		return err
	}

	cb := mqttclient.Callbacks{
		OnConnected: func() {
			m.mu.Lock()
			wasReconnecting := m.state == StateReconnecting
			m.state = StateConnected
			m.lastErr = ""
			m.mu.Unlock()
			m.broadcastStatus()
			// Only reapply subscriptions asynchronously on reconnect; initial
			// Connect applies them once right after sess.Connect returns so we
			// never block paho's callback goroutine or double-subscribe.
			if wasReconnecting {
				go m.reapplySubscriptions()
			}
		},
		OnConnectionLost: func(err error) {
			msg := ""
			if err != nil {
				msg = err.Error()
			}
			if spec.AutoReconnect {
				m.setState(StateReconnecting, msg)
			} else {
				m.setState(StateDisconnected, msg)
			}
		},
		OnReconnecting: func(err error) {
			msg := ""
			if err != nil {
				msg = err.Error()
			}
			m.setState(StateReconnecting, msg)
		},
		OnMessage: m.enqueue,
	}

	sess, err := m.srv.factory.Open(spec, cb)
	if err != nil {
		m.setState(StateError, err.Error())
		return err
	}

	m.mu.Lock()
	m.sess = sess
	m.state = StateConnecting
	m.lastErr = ""
	m.disableAutoResub = spec.DisableAutoResub
	m.mu.Unlock()
	m.broadcastStatus()

	connectCtx := ctx
	if spec.ConnectTimeout > 0 {
		var cancel context.CancelFunc
		connectCtx, cancel = context.WithTimeout(ctx, spec.ConnectTimeout+2*time.Second)
		defer cancel()
	}
	if err := sess.Connect(connectCtx); err != nil {
		_ = sess.Close()
		m.mu.Lock()
		m.sess = nil
		m.mu.Unlock()
		m.setState(StateError, err.Error())
		return err
	}

	m.mu.Lock()
	m.state = StateConnected
	m.connectedAt = time.Now()
	m.mu.Unlock()
	m.broadcastStatus()

	m.mu.Lock()
	filters := make([]mqttclient.TopicFilter, 0, len(m.order))
	filters = append(filters, m.order...)
	m.mu.Unlock()
	if len(filters) > 0 {
		if err := sess.Subscribe(ctx, filters); err != nil {
			m.setState(StateError, err.Error())
			return err
		}
	}
	return nil
}

// Disconnect closes the broker session gracefully.
func (m *managed) Disconnect(ctx context.Context) error {
	m.mu.Lock()
	sess := m.sess
	if sess == nil {
		m.state = StateDisconnected
		m.mu.Unlock()
		m.broadcastStatus()
		return nil
	}
	m.sess = nil
	m.state = StateDisconnected
	m.mu.Unlock()

	err := sess.Disconnect(ctx)
	_ = sess.Close()
	m.broadcastStatus()
	return err
}

func (m *managed) shutdown() {
	m.stopOnce.Do(func() {
		close(m.stop)
		m.cancelIdle()
		m.mu.Lock()
		sess := m.sess
		m.sess = nil
		store := m.store
		m.mu.Unlock()
		if sess != nil {
			_ = sess.Close()
		}
		if store != nil {
			_ = store.Close()
		}
	})
}

func (m *managed) setState(state, lastErr string) {
	m.mu.Lock()
	m.state = state
	m.lastErr = lastErr
	m.mu.Unlock()
	m.broadcastStatus()
}

func (m *managed) stateSnapshot() (string, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state, m.lastErr
}

func (m *managed) connSnapshot() Connection {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.conn
}

func (m *managed) reapplySubscriptions() {
	m.mu.Lock()
	sess := m.sess
	filters := append([]mqttclient.TopicFilter(nil), m.order...)
	disabled := m.disableAutoResub
	m.mu.Unlock()
	if disabled {
		return
	}
	if sess == nil || len(filters) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = sess.Subscribe(ctx, filters)
}

// Subscribe adds subscriptions and applies them when connected.
func (m *managed) Subscribe(ctx context.Context, filters []mqttclient.TopicFilter) error {
	if m.srv.cfg.ReadOnly {
		return errors.New("mqttui: read-only mode")
	}
	if len(filters) == 0 {
		return errors.New("mqttui: no topics")
	}
	for _, f := range filters {
		if strings.TrimSpace(f.Topic) == "" {
			return errors.New("mqttui: empty topic filter")
		}
		if f.QoS > 2 {
			return fmt.Errorf("mqttui: invalid QoS %d", f.QoS)
		}
		if !allowedFilter(m.srv.cfg.AllowSubscribe, f.Topic) {
			return fmt.Errorf("mqttui: subscribing to %q is not allowed", f.Topic)
		}
	}

	m.mu.Lock()
	for _, f := range filters {
		if _, ok := m.subs[f.Topic]; !ok {
			m.order = append(m.order, f)
		}
		m.subs[f.Topic] = f.QoS
	}
	sess := m.sess
	m.mu.Unlock()

	if sess != nil {
		if err := sess.Subscribe(ctx, filters); err != nil {
			return err
		}
	}
	m.broadcastStatus()
	return nil
}

// Unsubscribe removes subscriptions.
func (m *managed) Unsubscribe(ctx context.Context, topics []string) error {
	if m.srv.cfg.ReadOnly {
		return errors.New("mqttui: read-only mode")
	}
	if len(topics) == 0 {
		return errors.New("mqttui: no topics")
	}
	m.mu.Lock()
	for _, t := range topics {
		delete(m.subs, t)
	}
	kept := m.order[:0]
	for _, f := range m.order {
		if _, ok := m.subs[f.Topic]; ok {
			kept = append(kept, f)
		}
	}
	m.order = kept
	sess := m.sess
	m.mu.Unlock()

	if sess != nil {
		if err := sess.Unsubscribe(ctx, topics); err != nil {
			return err
		}
	}
	m.broadcastStatus()
	return nil
}

// Publish sends one message to the broker.
func (m *managed) Publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error {
	if m.srv.cfg.ReadOnly {
		return errors.New("mqttui: read-only mode")
	}
	if topic == "" {
		return errors.New("mqttui: empty topic")
	}
	if qos > 2 {
		return fmt.Errorf("mqttui: invalid QoS %d", qos)
	}
	if !allowedFilter(m.srv.cfg.AllowPublish, topic) {
		return fmt.Errorf("mqttui: publishing to %q is not allowed", topic)
	}
	m.mu.Lock()
	sess := m.sess
	state := m.state
	m.mu.Unlock()
	if sess == nil || state != StateConnected {
		return errors.New("mqttui: connection is not established")
	}
	if err := sess.Publish(ctx, topic, payload, qos, retain); err != nil {
		return err
	}
	cp := make([]byte, len(payload))
	copy(cp, payload)
	m.enqueue(mqttclient.Message{
		Topic:      topic,
		Payload:    cp,
		QoS:        qos,
		Retain:     retain,
		Out:        true,
		ReceivedAt: time.Now(),
	})
	return nil
}

// Subscriptions returns the current subscription set.
func (m *managed) Subscriptions() []mqttclient.TopicFilter {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]mqttclient.TopicFilter, len(m.order))
	copy(out, m.order)
	return out
}

// statusDTO is the payload of /status and of the initial stream frame.
type statusDTO struct {
	ID            string                   `json:"id"`
	Name          string                   `json:"name"`
	Source        string                   `json:"source"`
	State         string                   `json:"state"`
	LastError     string                   `json:"lastError,omitempty"`
	Broker        string                   `json:"broker"`
	Subscriptions []mqttclient.TopicFilter `json:"subscriptions"`
	Received      uint64                   `json:"received"`
	Dropped       uint64                   `json:"dropped"`
	BytesIn       uint64                   `json:"bytesIn"`
	Storage       *storeStats              `json:"storage,omitempty"`
}

func (m *managed) Status() statusDTO {
	state, lastErr := m.stateSnapshot()
	conn := m.connSnapshot()
	dto := statusDTO{
		ID:            conn.ID,
		Name:          conn.Name,
		Source:        conn.Source,
		State:         state,
		LastError:     lastErr,
		Broker:        conn.Spec.Broker,
		Subscriptions: m.Subscriptions(),
		Received:      m.received.Load(),
		Dropped:       m.dropped.Load(),
		BytesIn:       m.bytesIn.Load(),
	}
	if m.store != nil {
		st := m.store.Stats(m.srv.cfg.MaxTopicStats)
		dto.Storage = &st
	}
	return dto
}

func (m *managed) sendStatus(v *viewer) {
	frame, err := json.Marshal(struct {
		Type   string    `json:"type"`
		Status statusDTO `json:"status"`
	}{Type: "status", Status: m.Status()})
	if err != nil {
		return
	}
	v.push(frame)
}

func (m *managed) broadcastStatus() {
	frame, err := json.Marshal(struct {
		Type   string    `json:"type"`
		Status statusDTO `json:"status"`
	}{Type: "status", Status: m.Status()})
	if err != nil {
		return
	}
	m.fanout(frame)
}

func (m *managed) broadcastStats() {
	if m.viewerCount() == 0 {
		return
	}
	var storage *storeStats
	if m.store != nil {
		st := m.store.Stats(m.srv.cfg.MaxTopicStats)
		storage = &st
	}
	frame, err := json.Marshal(struct {
		Type     string      `json:"type"`
		Received uint64      `json:"received"`
		BytesIn  uint64      `json:"bytesIn"`
		Dropped  uint64      `json:"dropped"`
		Storage  *storeStats `json:"storage,omitempty"`
	}{
		Type:     "stats",
		Received: m.received.Load(),
		BytesIn:  m.bytesIn.Load(),
		Dropped:  m.dropped.Load(),
		Storage:  storage,
	})
	if err != nil {
		return
	}
	m.fanout(frame)
}

// Messages returns stored messages. before/after are sequence cursors; from/to
// are nanosecond timestamps for range drill-down.
func (m *managed) Messages(before, after uint64, from, to int64, limit, offset int) []Entry {
	if m.store != nil {
		switch {
		case after > 0:
			return m.store.After(after, limit)
		case from > 0 || to > 0:
			return m.store.Range(from, to, limit, offset)
		case before > 0:
			return m.store.Before(before, limit)
		default:
			return m.store.LastN(limit)
		}
	}
	ring := m.ringSnapshot()
	out := make([]Entry, 0, len(ring))
	for _, e := range ring {
		if after > 0 && e.Seq <= after {
			continue
		}
		if before > 0 && e.Seq >= before {
			continue
		}
		if from > 0 && e.Ts < from {
			continue
		}
		if to > 0 && e.Ts > to {
			continue
		}
		if m.store != nil && m.store.tomb.blocked(e) {
			continue
		}
		out = append(out, e)
	}
	if offset > 0 && offset < len(out) {
		out = out[offset:]
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

func (m *managed) Search(from, to int64, topic, payload string, limit int) []Entry {
	if m.store != nil {
		return m.store.Search(from, to, topic, payload, limit)
	}
	return nil
}

func (m *managed) Export(w interface {
	Write([]byte) (int, error)
}, from, to int64) (int, error) {
	if m.store != nil {
		return m.store.Export(w, from, to)
	}
	out := m.ringSnapshot()
	n := 0
	for _, e := range out {
		if from > 0 && e.Ts < from {
			continue
		}
		if to > 0 && e.Ts > to {
			continue
		}
		dto := toDTO(e)
		b, err := json.Marshal(dto)
		if err != nil {
			return n, err
		}
		if _, err := w.Write(append(b, '\n')); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// DeleteMessage removes one stored message (single row delete from the UI).
func (m *managed) DeleteMessage(seq uint64) error {
	if m.srv.cfg.ReadOnly {
		return errors.New("mqttui: read-only mode")
	}
	if seq == 0 {
		return errors.New("mqttui: seq is required")
	}
	m.ringMu.Lock()
	for i, e := range m.ring {
		if e.Seq == seq {
			m.ring = append(m.ring[:i], m.ring[i+1:]...)
			break
		}
	}
	m.ringMu.Unlock()
	if m.store != nil {
		return m.store.tomb.add(tombRange{Kind: "seq", From: int64(seq), To: int64(seq)})
	}
	return nil
}

func (m *managed) DeleteMessages(from, to int64, all bool) error {
	if m.srv.cfg.ReadOnly {
		return errors.New("mqttui: read-only mode")
	}
	if all {
		m.ringMu.Lock()
		m.ring = nil
		m.ringMu.Unlock()
		if m.store != nil {
			return m.store.DeleteAll()
		}
		return nil
	}
	if m.store != nil {
		return m.store.DeleteRange(from, to)
	}
	return errors.New("mqttui: range delete needs a data directory")
}

// connectOverrides are per-connect overrides supplied by the UI.
type connectOverrides struct {
	ClientID             *string `json:"clientId"`
	ClientIDWithTime     *bool   `json:"clientIdWithTime"`
	Username             *string `json:"username"`
	Password             *string `json:"password"`
	CleanSession         *bool   `json:"cleanSession"`
	KeepAliveSeconds     *int    `json:"keepAliveSeconds"`
	DisableAutoResub     *bool   `json:"disableAutoResub"`
	MaxReconnectAttempts *int    `json:"maxReconnectAttempts"`
}

func (o *connectOverrides) apply(spec *mqttclient.Spec) {
	if o == nil {
		return
	}
	if o.ClientID != nil {
		spec.ClientID = *o.ClientID
	}
	if o.Username != nil {
		spec.Username = *o.Username
	}
	if o.Password != nil {
		spec.Password = *o.Password
	}
	if o.CleanSession != nil {
		spec.CleanSession = *o.CleanSession
	}
	if o.ClientIDWithTime != nil {
		spec.ClientIDWithTime = *o.ClientIDWithTime
	}
	if o.KeepAliveSeconds != nil {
		spec.KeepAlive = time.Duration(*o.KeepAliveSeconds) * time.Second
	}
	if o.DisableAutoResub != nil {
		spec.DisableAutoResub = *o.DisableAutoResub
	}
	if o.MaxReconnectAttempts != nil {
		spec.MaxReconnectAttempts = *o.MaxReconnectAttempts
	}
}

// allowedFilter reports whether a topic matches one of the configured
// whitelists. An empty whitelist allows everything.
func allowedFilter(allow []string, topic string) bool {
	if len(allow) == 0 {
		return true
	}
	for _, pattern := range allow {
		if matchTopicPattern(pattern, topic) {
			return true
		}
	}
	return false
}

// matchTopicPattern implements MQTT wildcard matching: '+' matches one level,
// '#' matches the remaining levels, everything else must be equal.
func matchTopicPattern(pattern, topic string) bool {
	p := strings.Split(pattern, "/")
	t := strings.Split(topic, "/")
	for i := 0; i < len(p); i++ {
		if p[i] == "#" {
			return true
		}
		if i >= len(t) {
			return false
		}
		if p[i] == "+" {
			continue
		}
		if p[i] != t[i] {
			return false
		}
	}
	return len(p) == len(t)
}

// ensureDir exists for tests that point DataDir at a temp tree.
func ensureDir(dir string) error { return os.MkdirAll(dir, 0o700) }
