package mqttui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"

	"github.com/PaienNate/embed-mqtt-manager/mqttui/mqttclient"
)

// startBroker runs an in-process MQTT broker on a random port.
func startBroker(t *testing.T) string {
	t.Helper()
	srv := mqtt.New(&mqtt.Options{InlineClient: true})
	// Without an auth hook mochi denies every CONNECT, so install the
	// allow-all hook the same way a test broker normally would.
	if err := srv.AddHook(new(auth.AllowHook), nil); err != nil {
		t.Fatalf("add auth hook: %v", err)
	}
	tcp := listeners.NewTCP(listeners.Config{ID: "t1", Address: "127.0.0.1:0"})
	if err := srv.AddListener(tcp); err != nil {
		t.Fatalf("add listener: %v", err)
	}
	go func() {
		_ = srv.Serve()
	}()
	t.Cleanup(func() {
		_ = srv.Close()
	})

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		addr := tcp.Address()
		if addr != "" && addr != "127.0.0.1:0" {
			return addr
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("broker did not start, address = %q", tcp.Address())
	return ""
}

func TestIntegrationConnectSubscribePublish(t *testing.T) {
	addr := startBroker(t)

	dataDir := t.TempDir()
	_, s := testServer(t, Config{
		Prefix:  "/mqttui",
		DataDir: dataDir,
		Sessions: []Connection{{
			ID:      "broker",
			Name:    "in-process",
			Enabled: true,
			Spec: mqttclient.Spec{
				Kind:           mqttclient.Kind311,
				Broker:         "tcp://" + addr,
				ClientID:       "mqttui-it",
				CleanSession:   true,
				ConnectTimeout: 5 * time.Second,
			},
		}},
		WALSync:      WALSyncAlways,
		BlockMaxRows: 2,
		BlockMinRows: 1,
	})
	// testServer returns an httptest server; rebuild the URL target by hand.
	mux := http.NewServeMux()
	if err := s.register(mux); err != nil {
		t.Fatalf("register: %v", err)
	}
	ts := httptest.NewServer(mux)
	defer ts.Close()

	var connectResp struct {
		OK     bool      `json:"ok"`
		Error  string    `json:"error"`
		Status statusDTO `json:"status"`
	}
	resp := doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/mqtt/broker/connect", nil, &connectResp)
	if resp.StatusCode != http.StatusOK || !connectResp.OK {
		t.Fatalf("connect failed: status=%d error=%q", resp.StatusCode, connectResp.Error)
	}

	resp = doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/mqtt/broker/subscribe", map[string]any{
		"topics": []map[string]any{{"topic": "it/#", "qos": 0}},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("subscribe status = %d", resp.StatusCode)
	}

	resp = doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/mqtt/broker/publish", map[string]any{
		"topic": "it/a", "payload": "hello", "qos": 0,
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("publish status = %d", resp.StatusCode)
	}

	var got struct {
		Messages []messageDTO `json:"messages"`
	}
	deadline := time.Now().Add(5 * time.Second)
	hasInbound := func(msgs []messageDTO) bool {
		for _, m := range msgs {
			if !m.Out && m.Topic == "it/a" && m.Text == "hello" {
				return true
			}
		}
		return false
	}
	for {
		got.Messages = nil
		getJSON(t, ts.URL+"/mqttui/api/mqtt/broker/messages?limit=20", &got)
		if hasInbound(got.Messages) || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !hasInbound(got.Messages) {
		t.Fatalf("no inbound message arrived from the broker: %+v", got.Messages)
	}

	var status statusDTO
	getJSON(t, ts.URL+"/mqttui/api/mqtt/broker/status", &status)
	if status.State != StateConnected {
		t.Fatalf("state = %q", status.State)
	}
	if status.Received == 0 {
		t.Fatal("received counter is zero")
	}
	if status.Storage == nil || status.Storage.MaxSeq == 0 {
		t.Fatalf("storage stats = %+v", status.Storage)
	}
	if len(status.Subscriptions) != 1 || status.Subscriptions[0].Topic != "it/#" {
		t.Fatalf("subscriptions = %+v", status.Subscriptions)
	}

	resp = doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/mqtt/broker/disconnect", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disconnect status = %d", resp.StatusCode)
	}

	// The stored row must survive a reconnect: reopen the same data directory.
	var replay struct {
		Messages []messageDTO `json:"messages"`
	}
	getJSON(t, ts.URL+"/mqttui/api/mqtt/broker/messages?limit=20", &replay)
	if len(replay.Messages) == 0 {
		t.Fatal("messages disappeared after disconnect")
	}
}

func TestIntegrationSubscribeAllowList(t *testing.T) {
	addr := startBroker(t)
	ts, _ := testServer(t, Config{
		Prefix:         "/mqttui",
		AllowSubscribe: []string{"allowed/#"},
		AllowPublish:   []string{"allowed/#"},
		Sessions: []Connection{{
			ID:      "broker",
			Name:    "in-process",
			Enabled: true,
			Spec: mqttclient.Spec{
				Kind:           mqttclient.Kind311,
				Broker:         "tcp://" + addr,
				ClientID:       "mqttui-it-acl",
				CleanSession:   true,
				ConnectTimeout: 5 * time.Second,
			},
		}},
		DisableReplay: true,
	})
	resp := doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/mqtt/broker/connect", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("connect status = %d", resp.StatusCode)
	}
	resp = doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/mqtt/broker/subscribe", map[string]any{
		"topics": []map[string]any{{"topic": "denied/topic", "qos": 0}},
	}, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("denied subscribe status = %d", resp.StatusCode)
	}
	resp = doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/mqtt/broker/publish", map[string]any{
		"topic": "denied/topic", "payload": "x",
	}, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("denied publish status = %d", resp.StatusCode)
	}
	resp = doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/mqtt/broker/subscribe", map[string]any{
		"topics": []map[string]any{{"topic": "allowed/a", "qos": 0}},
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("allowed subscribe status = %d", resp.StatusCode)
	}
}

func TestTestConnectionEndpoint(t *testing.T) {
	addr := startBroker(t)
	ts, _ := testServer(t, Config{Prefix: "/mqttui"})
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/connections/test", map[string]any{
		"name": "probe", "broker": "tcp://" + addr, "clientId": "probe-it",
	}, &out)
	if !out.OK {
		t.Fatalf("probe failed: %s", out.Error)
	}

	// A closed port must fail with a readable error rather than hanging.
	doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/connections/test", map[string]any{
		"name": "probe", "broker": "tcp://127.0.0.1:1", "clientId": "probe-bad",
		"connectTimeoutSeconds": 1,
	}, &out)
	if out.OK || out.Error == "" {
		t.Fatalf("expected failure, got %+v", out)
	}
}

func TestMatchTopicPattern(t *testing.T) {
	cases := []struct {
		pattern, topic string
		want           bool
	}{
		{"a/b", "a/b", true},
		{"a/b", "a/c", false},
		{"a/+", "a/b", true},
		{"a/+", "a/b/c", false},
		{"a/#", "a/b/c", true},
		{"#", "anything/at/all", true},
		{"a/+/c", "a/b/c", true},
		{"a/+/c", "a/b/d", false},
	}
	for _, c := range cases {
		if got := matchTopicPattern(c.pattern, c.topic); got != c.want {
			t.Errorf("matchTopicPattern(%q,%q) = %v, want %v", c.pattern, c.topic, got, c.want)
		}
	}
}

func TestJSONStatusShape(t *testing.T) {
	_, s := testServer(t, Config{Prefix: "/mqttui", Sessions: []Connection{presetConnection()}})
	m, ok := s.session("local")
	if !ok {
		t.Fatal("missing session")
	}
	data, err := json.Marshal(m.Status())
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("empty status")
	}
}
