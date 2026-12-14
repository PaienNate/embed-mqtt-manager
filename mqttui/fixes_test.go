package mqttui

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/PaienNate/embed-mqtt-manager/mqttui/mqttclient"
	"github.com/PaienNate/embed-mqtt-manager/mqttui/pahov3"
)

func TestStoreConnectionsHydratedAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	storePath := filepath.Join(dir, "connections.json")
	st1, err := NewFileStore(storePath)
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	h1, err := New(Config{Prefix: "/mqttui", Store: st1, DataDir: dir, Factory: stubFactory{}})
	if err != nil {
		t.Fatalf("New #1: %v", err)
	}
	mux1 := http.NewServeMux()
	if err := h1.Register(mux1); err != nil {
		t.Fatalf("Register #1: %v", err)
	}

	body := `{"name":"Saved Broker","broker":"tcp://127.0.0.1:1883","username":"u1","password":"secret-password"}`
	req := httptest.NewRequest(http.MethodPost, "/mqttui/api/connections", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux1.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("create status=%d body=%s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" {
		t.Fatalf("decode created: %v body=%s", err, rec.Body.String())
	}
	_ = h1.Close()

	// Simulate process restart with a fresh FileStore and Handle.
	st2, err := NewFileStore(storePath)
	if err != nil {
		t.Fatalf("NewFileStore #2: %v", err)
	}
	h2, err := New(Config{Prefix: "/mqttui", Store: st2, DataDir: dir, Factory: stubFactory{}})
	if err != nil {
		t.Fatalf("New #2: %v", err)
	}
	defer func() { _ = h2.Close() }()
	mux2 := http.NewServeMux()
	if err := h2.Register(mux2); err != nil {
		t.Fatalf("Register #2: %v", err)
	}

	rec2 := httptest.NewRecorder()
	mux2.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/mqttui/api/mqtt/"+created.ID+"/status", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 after restart, got %d body=%s", rec2.Code, rec2.Body.String())
	}

	// Test endpoint with existing ID reuses stored password.
	var capturedSpec mqttclient.Spec
	h3, err := New(Config{
		Prefix:  "/mqttui",
		Store:   st2,
		DataDir: dir,
		Factory: factoryFunc(func(spec mqttclient.Spec, cb mqttclient.Callbacks) (mqttclient.Session, error) {
			capturedSpec = spec
			return &stubSession{cb: cb}, nil
		}),
	})
	if err != nil {
		t.Fatalf("New #3: %v", err)
	}
	defer func() { _ = h3.Close() }()
	mux3 := http.NewServeMux()
	_ = h3.Register(mux3)
	testBody := `{"id":"` + created.ID + `","name":"Saved Broker","broker":"tcp://127.0.0.1:1883","username":"u1"}`
	treq := httptest.NewRequest(http.MethodPost, "/mqttui/api/connections/test", bytes.NewBufferString(testBody))
	treq.Header.Set("Content-Type", "application/json")
	trec := httptest.NewRecorder()
	mux3.ServeHTTP(trec, treq)
	if trec.Code != http.StatusOK {
		t.Fatalf("test status=%d body=%s", trec.Code, trec.Body.String())
	}
	if capturedSpec.Password != "secret-password" {
		t.Fatalf("expected stored password reused, got %q", capturedSpec.Password)
	}
}

func TestPahov3FailsFastOnBrokerRejection(t *testing.T) {
	// Spin up a minimal fake broker that immediately replies with MQTT 3.1.1
	// CONNACK Return Code 0x05 (Not Authorized) and closes the socket.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		buf := make([]byte, 256)
		_, _ = conn.Read(buf)
		// CONNACK: type=0x20, remainingLen=2, flags=0, rc=0x05 (Not Authorized)
		_, _ = conn.Write([]byte{0x20, 0x02, 0x00, 0x05})
	}()

	sess, err := pahov3.New().Open(mqttclient.Spec{
		Kind:           mqttclient.Kind311,
		Broker:         "tcp://" + ln.Addr().String(),
		ConnectTimeout: 10 * time.Second,
		CleanSession:   true,
		AutoReconnect:  true,
	}, mqttclient.Callbacks{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = sess.Close() }()

	start := time.Now()
	err = sess.Connect(context.Background())
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected broker rejection error, got nil")
	}
	if elapsed > 3*time.Second {
		t.Fatalf("Connect took %v (expected fast-fail, not ConnectRetry timeout); err=%v", elapsed, err)
	}
}

func TestOutboundPublishPersistedAndConcurrentUpdateSafe(t *testing.T) {
	dir := t.TempDir()
	st, err := NewFileStore(filepath.Join(dir, "connections.json"))
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	h, err := New(Config{Prefix: "/mqttui", Store: st, DataDir: dir, Factory: stubFactory{}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer func() { _ = h.Close() }()
	mux := http.NewServeMux()
	_ = h.Register(mux)

	req := httptest.NewRequest(http.MethodPost, "/mqttui/api/connections", bytes.NewBufferString(`{"name":"Alpha","broker":"tcp://127.0.0.1:1883"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	creq := httptest.NewRequest(http.MethodPost, "/mqttui/api/mqtt/"+created.ID+"/connect", bytes.NewBufferString(`{}`))
	creq.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(httptest.NewRecorder(), creq)

	preq := httptest.NewRequest(http.MethodPost, "/mqttui/api/mqtt/"+created.ID+"/publish", bytes.NewBufferString(`{"topic":"cmd/ping","payload":"hello","encoding":"utf8","qos":0}`))
	preq.Header.Set("Content-Type", "application/json")
	prec := httptest.NewRecorder()
	mux.ServeHTTP(prec, preq)
	if prec.Code != http.StatusOK {
		t.Fatalf("publish status=%d body=%s", prec.Code, prec.Body.String())
	}

	// Wait briefly for managed.run() to process queued outbound message.
	deadline := time.Now().Add(2 * time.Second)
	var gotOut bool
	for time.Now().Before(deadline) {
		mrec := httptest.NewRecorder()
		mux.ServeHTTP(mrec, httptest.NewRequest(http.MethodGet, "/mqttui/api/mqtt/"+created.ID+"/messages?limit=10", nil))
		var resp struct {
			Messages []messageDTO `json:"messages"`
		}
		if json.Unmarshal(mrec.Body.Bytes(), &resp) == nil {
			for _, m := range resp.Messages {
				if m.Topic == "cmd/ping" && m.Text == "hello" && m.Out {
					gotOut = true
					break
				}
			}
		}
		if gotOut {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !gotOut {
		t.Fatal("expected outbound published message to be stored with out=true")
	}

	// Concurrent update + list + status race check.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(3)
		go func() {
			defer wg.Done()
			ureq := httptest.NewRequest(http.MethodPut, "/mqttui/api/connections/"+created.ID, bytes.NewBufferString(`{"name":"Alpha Updated","broker":"tcp://127.0.0.1:1883"}`))
			ureq.Header.Set("Content-Type", "application/json")
			mux.ServeHTTP(httptest.NewRecorder(), ureq)
		}()
		go func() {
			defer wg.Done()
			mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/mqttui/api/connections", nil))
		}()
		go func() {
			defer wg.Done()
			mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/mqttui/api/mqtt/"+created.ID+"/status", nil))
		}()
	}
	wg.Wait()
}

type factoryFunc func(spec mqttclient.Spec, cb mqttclient.Callbacks) (mqttclient.Session, error)

func (f factoryFunc) Open(spec mqttclient.Spec, cb mqttclient.Callbacks) (mqttclient.Session, error) {
	return f(spec, cb)
}

type stubFactory struct{}

func (stubFactory) Open(_ mqttclient.Spec, cb mqttclient.Callbacks) (mqttclient.Session, error) {
	return &stubSession{cb: cb}, nil
}

type stubSession struct {
	cb   mqttclient.Callbacks
	subs []mqttclient.TopicFilter
}

func (s *stubSession) Kind() mqttclient.Kind            { return mqttclient.Kind311 }
func (s *stubSession) Connect(context.Context) error    { return nil }
func (s *stubSession) Disconnect(context.Context) error { return nil }
func (s *stubSession) Subscribe(_ context.Context, f []mqttclient.TopicFilter) error {
	s.subs = append(s.subs, f...)
	return nil
}
func (s *stubSession) Unsubscribe(context.Context, []string) error               { return nil }
func (s *stubSession) Publish(context.Context, string, []byte, byte, bool) error { return nil }
func (s *stubSession) Subscriptions() []mqttclient.TopicFilter                   { return s.subs }
func (s *stubSession) Close() error                                              { return nil }
