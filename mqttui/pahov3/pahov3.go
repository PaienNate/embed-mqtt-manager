// Package pahov3 adapts paho.mqtt.golang (MQTT 3.1 / 3.1.1) to
// mqttclient.Session.
//
// paho runs callbacks on its own delivery goroutine; they must never block, so
// this adapter only forwards messages to the caller's callback. Everything that
// can block (publish, subscribe, disconnect) is done with a token timeout
// derived from the caller's context.
package pahov3

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"github.com/PaienNate/embed-mqtt-manager/mqttui/mqttclient"
)

const (
	defaultKeepAlive      = 30 * time.Second
	defaultConnectTimeout = 10 * time.Second
	defaultReconnectDelay = 1 * time.Second
	defaultPublishTimeout = 5 * time.Second
)

// New returns the MQTT 3.1.1 factory.
func New() mqttclient.Factory { return factory{} }

type factory struct{}

func (factory) Open(spec mqttclient.Spec, cb mqttclient.Callbacks) (mqttclient.Session, error) {
	if spec.Kind != 0 && spec.Kind != mqttclient.Kind311 {
		return nil, fmt.Errorf("pahov3: unsupported protocol kind %d (MQTT 5.0 needs a separate adapter)", spec.Kind)
	}
	if spec.V5 != nil {
		return nil, mqttclient.ErrUnsupported
	}
	opts, err := clientOptions(spec)
	if err != nil {
		return nil, err
	}
	s := &session{
		spec:  spec,
		cb:    cb,
		subs:  make(map[string]byte),
		order: make([]mqttclient.TopicFilter, 0, 4),
	}
	opts.SetOnConnectHandler(func(c mqtt.Client) {
		s.connected.Store(true)
		s.resubscribe(c)
		if s.cb.OnConnected != nil {
			s.cb.OnConnected()
		}
	})
	opts.SetConnectionLostHandler(func(_ mqtt.Client, err error) {
		s.connected.Store(false)
		if s.closed.Load() {
			return
		}
		if s.cb.OnConnectionLost != nil {
			s.cb.OnConnectionLost(err)
		}
	})
	opts.SetReconnectingHandler(func(c mqtt.Client, _ *mqtt.ClientOptions) {
		if s.closed.Load() {
			return
		}
		attempts := s.reconnects.Add(1)
		if max := spec.MaxReconnectAttempts; max > 0 && int(attempts) > max {
			s.closed.Store(true)
			c.Disconnect(0)
			if s.cb.OnConnectionLost != nil {
				s.cb.OnConnectionLost(fmt.Errorf("pahov3: giving up after %d reconnect attempts", max))
			}
			return
		}
		if s.cb.OnReconnecting != nil {
			s.cb.OnReconnecting(errors.New("mqttui: reconnecting"))
		}
	})
	s.cli = mqtt.NewClient(opts)
	return s, nil
}

func clientOptions(spec mqttclient.Spec) (*mqtt.ClientOptions, error) {
	broker := strings.TrimSpace(spec.Broker)
	if broker == "" {
		return nil, errors.New("pahov3: empty broker address")
	}
	if !strings.Contains(broker, "://") {
		broker = "tcp://" + broker
	}

	opts := mqtt.NewClientOptions().AddBroker(broker)
	opts.SetProtocolVersion(4) // 3.1.1
	clientID := spec.ClientID
	if clientID == "" {
		clientID = "mqttui-" + randomID()
	}
	if spec.ClientIDWithTime {
		clientID = fmt.Sprintf("%s_%d", clientID, time.Now().Unix())
	}
	opts.SetClientID(clientID)
	if spec.Username != "" {
		opts.SetUsername(spec.Username)
	}
	if spec.Password != "" {
		opts.SetPassword(spec.Password)
	}

	keepAlive := spec.KeepAlive
	if keepAlive <= 0 {
		keepAlive = defaultKeepAlive
	}
	opts.SetKeepAlive(keepAlive)

	timeout := spec.ConnectTimeout
	if timeout <= 0 {
		timeout = defaultConnectTimeout
	}
	opts.SetConnectTimeout(timeout)

	opts.SetCleanSession(spec.CleanSession)
	opts.SetAutoReconnect(spec.AutoReconnect)
	opts.SetConnectRetry(spec.AutoReconnect)
	opts.SetConnectRetryInterval(defaultReconnectDelay)
	opts.SetMaxReconnectInterval(maxDuration(spec.ReconnectPeriod, defaultReconnectDelay))
	// paho remembers our subscriptions and replays them on reconnect when
	// CleanSession is false; the adapter additionally resubscribes explicitly so
	// a broker-side session reset cannot silently drop the UI subscriptions.
	opts.SetResumeSubs(spec.AutoReconnect)
	opts.SetOrderMatters(false)

	if spec.Will != nil && spec.Will.Topic != "" {
		opts.SetWill(spec.Will.Topic, spec.Will.Payload, spec.Will.QoS, spec.Will.Retain)
	}

	if spec.TLS != nil {
		cfg, err := tlsConfig(spec.TLS, broker)
		if err != nil {
			return nil, err
		}
		opts.SetTLSConfig(cfg)
	}
	return opts, nil
}

func tlsConfig(spec *mqttclient.TLSSpec, broker string) (*tls.Config, error) {
	cfg := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: spec.InsecureSkipVerify, //nolint:gosec // explicit user choice, surfaced in the UI
		ServerName:         spec.ServerName,
	}
	if len(spec.ALPN) > 0 {
		cfg.NextProtos = append([]string(nil), spec.ALPN...)
	}
	if spec.CAFile != "" {
		pem, err := os.ReadFile(spec.CAFile)
		if err != nil {
			return nil, fmt.Errorf("pahov3: read CA: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("pahov3: CA file %s contains no certificate", spec.CAFile)
		}
		cfg.RootCAs = pool
	}
	if spec.CertFile != "" || spec.KeyFile != "" {
		if spec.CertFile == "" || spec.KeyFile == "" {
			return nil, errors.New("pahov3: both client certificate and key are required")
		}
		cert, err := tls.LoadX509KeyPair(spec.CertFile, spec.KeyFile)
		if err != nil {
			return nil, fmt.Errorf("pahov3: load client certificate: %w", err)
		}
		cfg.Certificates = []tls.Certificate{cert}
	}
	if cfg.ServerName == "" && (strings.HasPrefix(broker, "ssl://") || strings.HasPrefix(broker, "tls://") || strings.HasPrefix(broker, "wss://")) {
		cfg.ServerName = hostOf(broker)
	}
	return cfg, nil
}

type session struct {
	spec mqttclient.Spec
	cb   mqttclient.Callbacks
	cli  mqtt.Client

	mu    sync.RWMutex
	subs  map[string]byte
	order []mqttclient.TopicFilter

	connected  atomic.Bool
	closed     atomic.Bool
	reconnects atomic.Int32
}

func (s *session) Kind() mqttclient.Kind { return mqttclient.Kind311 }

func (s *session) Connect(ctx context.Context) error {
	if s.closed.Load() {
		return errors.New("pahov3: session closed")
	}
	tok := s.cli.Connect()
	if err := waitToken(ctx, tok, s.timeout()); err != nil {
		return err
	}
	return nil
}

func (s *session) Disconnect(ctx context.Context) error {
	if s.closed.Load() {
		return nil
	}
	done := make(chan struct{})
	go func() {
		if s.cli.IsConnectionOpen() {
			s.cli.Disconnect(100)
		}
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *session) Subscribe(ctx context.Context, filters []mqttclient.TopicFilter) error {
	if len(filters) == 0 {
		return nil
	}
	s.mu.Lock()
	for _, f := range filters {
		if f.Topic == "" {
			s.mu.Unlock()
			return errors.New("pahov3: empty topic filter")
		}
		if _, ok := s.subs[f.Topic]; !ok {
			s.order = append(s.order, mqttclient.TopicFilter{Topic: f.Topic, QoS: f.QoS})
		}
		s.subs[f.Topic] = f.QoS
	}
	s.mu.Unlock()

	if !s.cli.IsConnected() {
		// Applied by the on-connect handler. paho would otherwise return an
		// error token and the subscription would be lost.
		return nil
	}
	return s.subscribeNow(ctx, filters)
}

func (s *session) subscribeNow(ctx context.Context, filters []mqttclient.TopicFilter) error {
	for _, f := range filters {
		// Copy the loop variable: paho invokes the handler long after we return.
		filter := f
		tok := s.cli.Subscribe(filter.Topic, filter.QoS, func(_ mqtt.Client, m mqtt.Message) {
			if s.closed.Load() || s.cb.OnMessage == nil {
				return
			}
			payload := m.Payload()
			cp := make([]byte, len(payload))
			copy(cp, payload)
			s.cb.OnMessage(mqttclient.Message{
				Topic:      m.Topic(),
				Payload:    cp,
				QoS:        m.Qos(),
				Retain:     m.Retained(),
				Dup:        m.Duplicate(),
				ReceivedAt: time.Now(),
			})
		})
		if err := waitToken(ctx, tok, s.timeout()); err != nil {
			return fmt.Errorf("pahov3: subscribe %q: %w", filter.Topic, err)
		}
	}
	return nil
}

func (s *session) Unsubscribe(ctx context.Context, topics []string) error {
	if len(topics) == 0 {
		return nil
	}
	s.mu.Lock()
	for _, t := range topics {
		delete(s.subs, t)
	}
	kept := s.order[:0]
	for _, f := range s.order {
		if _, ok := s.subs[f.Topic]; ok {
			kept = append(kept, f)
		}
	}
	s.order = kept
	s.mu.Unlock()

	if !s.cli.IsConnected() {
		return nil
	}
	tok := s.cli.Unsubscribe(topics...)
	return waitToken(ctx, tok, s.timeout())
}

func (s *session) Publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error {
	if topic == "" {
		return errors.New("pahov3: empty topic")
	}
	if !s.cli.IsConnected() {
		return errors.New("pahov3: not connected")
	}
	tok := s.cli.Publish(topic, qos, retain, payload)
	timeout := s.timeout()
	if timeout < defaultPublishTimeout {
		timeout = defaultPublishTimeout
	}
	if err := waitToken(ctx, tok, timeout); err != nil {
		return fmt.Errorf("pahov3: publish %q: %w", topic, err)
	}
	return nil
}

func (s *session) Subscriptions() []mqttclient.TopicFilter {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]mqttclient.TopicFilter, len(s.order))
	copy(out, s.order)
	return out
}

func (s *session) Close() error {
	if !s.closed.CompareAndSwap(false, true) {
		return nil
	}
	// Disconnect(0) is synchronous in paho; calling it from Close avoids the
	// quiesce wait a graceful Disconnect would perform.
	if s.cli != nil && s.cli.IsConnected() {
		s.cli.Disconnect(0)
	}
	return nil
}

// resubscribe re-applies every stored filter on (re)connect so a broker that
// dropped the session state cannot leave the UI with no subscriptions.
func (s *session) resubscribe(cli mqtt.Client) {
	filters := s.Subscriptions()
	if len(filters) == 0 {
		return
	}
	bg, cancel := context.WithTimeout(context.Background(), s.timeout())
	defer cancel()
	for _, f := range filters {
		filter := f
		tok := cli.Subscribe(filter.Topic, filter.QoS, func(_ mqtt.Client, m mqtt.Message) {
			if s.closed.Load() || s.cb.OnMessage == nil {
				return
			}
			payload := m.Payload()
			cp := make([]byte, len(payload))
			copy(cp, payload)
			s.cb.OnMessage(mqttclient.Message{
				Topic:      m.Topic(),
				Payload:    cp,
				QoS:        m.Qos(),
				Retain:     m.Retained(),
				Dup:        m.Duplicate(),
				ReceivedAt: time.Now(),
			})
		})
		_ = waitToken(bg, tok, s.timeout())
	}
}

func (s *session) timeout() time.Duration {
	if s.spec.ConnectTimeout > 0 {
		return s.spec.ConnectTimeout
	}
	return defaultConnectTimeout
}

func waitToken(ctx context.Context, tok mqtt.Token, timeout time.Duration) error {
	if tok == nil {
		return nil
	}
	if timeout <= 0 {
		timeout = defaultPublishTimeout
	}
	wait := timeout
	if deadline, ok := ctx.Deadline(); ok {
		if d := time.Until(deadline); d > 0 && d < wait {
			wait = d
		}
	}
	if !tok.WaitTimeout(wait) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			return fmt.Errorf("pahov3: timed out after %s", wait)
		}
	}
	return tok.Error()
}

func randomID() string {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "000000000000"
	}
	return hex.EncodeToString(buf[:])
}

func hostOf(broker string) string {
	i := strings.Index(broker, "://")
	host := broker
	if i >= 0 {
		host = broker[i+3:]
	}
	if j := strings.IndexAny(host, "/?#"); j >= 0 {
		host = host[:j]
	}
	if j := strings.LastIndex(host, ":"); j > 0 && !strings.Contains(host[j:], "]") {
		host = host[:j]
	}
	return strings.Trim(host, "[]")
}

func maxDuration(a, b time.Duration) time.Duration {
	if a > b {
		return a
	}
	return b
}
