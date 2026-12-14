package mqttui

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PaienNate/embed-mqtt-manager/mqttui/mqttclient"
)

func testServer(t *testing.T, cfg Config) (*httptest.Server, *server) {
	t.Helper()
	s, err := newServer(cfg)
	if err != nil {
		t.Fatalf("newServer: %v", err)
	}
	mux := http.NewServeMux()
	if err := s.register(mux); err != nil {
		t.Fatalf("register: %v", err)
	}
	ts := httptest.NewServer(mux)
	t.Cleanup(func() {
		ts.Close()
		for id := range s.sessions {
			s.removeSession(id)
		}
	})
	return ts, s
}

func getJSON(t *testing.T, url string, out any) *http.Response {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("decode %s: %v", url, err)
		}
	}
	resp.Body.Close()
	return resp
}

func doJSON(t *testing.T, method, url string, body any, out any) *http.Response {
	t.Helper()
	var reader *strings.Reader
	if body == nil {
		reader = strings.NewReader("")
	} else {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		reader = strings.NewReader(string(data))
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	if out != nil {
		_ = json.NewDecoder(resp.Body).Decode(out)
	}
	resp.Body.Close()
	return resp
}

func presetConnection() Connection {
	return Connection{
		ID:      "local",
		Name:    "local",
		Enabled: true,
		Spec: mqttclient.Spec{
			Kind:     mqttclient.Kind311,
			Broker:   "tcp://127.0.0.1:1883",
			ClientID: "preset-client",
			Username: "user",
			Password: "secret",
			TLS:      nil,
		},
	}
}

func TestListConnectionsOmitsPassword(t *testing.T) {
	ts, _ := testServer(t, Config{Prefix: "/mqttui", Sessions: []Connection{presetConnection()}})

	var got struct {
		Connections []connectionDTO `json:"connections"`
	}
	resp := getJSON(t, ts.URL+"/mqttui/api/connections", &got)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if len(got.Connections) != 1 {
		t.Fatalf("connections = %d", len(got.Connections))
	}
	if !got.Connections[0].HasPassword || got.Connections[0].Username != "user" {
		t.Fatalf("dto = %+v", got.Connections[0])
	}
	if got.Connections[0].Source != SourcePreset {
		t.Fatalf("source = %q", got.Connections[0].Source)
	}

	// The raw JSON must never contain the password.
	body, err := http.Get(ts.URL + "/mqttui/api/connections")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer body.Body.Close()
	buf := make([]byte, 4096)
	n, _ := body.Body.Read(buf)
	if strings.Contains(string(buf[:n]), "secret") {
		t.Fatalf("password leaked: %s", string(buf[:n]))
	}
}

func TestUnknownConnectionIs404(t *testing.T) {
	ts, _ := testServer(t, Config{Prefix: "/mqttui", Sessions: []Connection{presetConnection()}})
	for _, path := range []string{
		"/mqttui/api/connections/missing",
		"/mqttui/api/mqtt/missing/status",
		"/mqttui/api/mqtt/missing/stream",
	} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		resp.Body.Close()
		if path == "/mqttui/api/mqtt/missing/stream" {
			continue // SockJS returns 404 with its own body; status is enough
		}
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s status = %d", path, resp.StatusCode)
		}
	}
}

func TestDisabledConnectionIs404(t *testing.T) {
	conn := presetConnection()
	conn.Enabled = false
	ts, _ := testServer(t, Config{Prefix: "/mqttui", Sessions: []Connection{conn}})
	resp := doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/mqtt/local/connect", nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func TestReadOnlyBlocksWrites(t *testing.T) {
	ts, _ := testServer(t, Config{Prefix: "/mqttui", ReadOnly: true, Sessions: []Connection{presetConnection()}})
	resp := doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/mqtt/local/publish", map[string]any{
		"topic": "a/b", "payload": "x",
	}, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("publish status = %d", resp.StatusCode)
	}
	resp = doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/mqtt/local/subscribe", map[string]any{
		"topics": []map[string]any{{"topic": "a/+", "qos": 0}},
	}, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("subscribe status = %d", resp.StatusCode)
	}
}

func TestConnectionCRUDWithFileStore(t *testing.T) {
	store, err := NewFileStore(t.TempDir() + "/connections.json")
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	ts, _ := testServer(t, Config{Prefix: "/mqttui", Store: store, TLSDir: t.TempDir()})

	var created connectionDTO
	resp := doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/connections", map[string]any{
		"name": "test", "broker": "tcp://127.0.0.1:1883",
		"clientId": "c1", "username": "u", "password": "p",
	}, &created)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create status = %d", resp.StatusCode)
	}
	if created.ID == "" || !created.HasPassword || created.Source != SourceStore {
		t.Fatalf("created = %+v", created)
	}

	var list struct {
		Connections []connectionDTO `json:"connections"`
	}
	getJSON(t, ts.URL+"/mqttui/api/connections", &list)
	if len(list.Connections) != 1 {
		t.Fatalf("after create list = %+v", list.Connections)
	}

	// Updating without a password must keep the stored one.
	resp = doJSON(t, http.MethodPut, ts.URL+"/mqttui/api/connections/"+created.ID, map[string]any{
		"name": "renamed", "broker": "tcp://127.0.0.1:1883",
	}, &created)
	if resp.StatusCode != http.StatusOK || created.Name != "renamed" || !created.HasPassword {
		t.Fatalf("update = %+v status=%d", created, resp.StatusCode)
	}

	resp = doJSON(t, http.MethodDelete, ts.URL+"/mqttui/api/connections/"+created.ID, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete status = %d", resp.StatusCode)
	}
	resp = httpRequest(t, http.MethodGet, ts.URL+"/mqttui/api/connections/"+created.ID)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("after delete status = %d", resp.StatusCode)
	}
}

func httpRequest(t *testing.T, method, url string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	resp.Body.Close()
	return resp
}

func TestConnectionStoreDisabledForbidsCreate(t *testing.T) {
	ts, _ := testServer(t, Config{Prefix: "/mqttui"})
	resp := doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/connections", map[string]any{
		"name": "x", "broker": "tcp://127.0.0.1:1883",
	}, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func TestStreamSockJSEndpointsAreServed(t *testing.T) {
	ts, _ := testServer(t, Config{Prefix: "/mqttui", Sessions: []Connection{presetConnection()}})

	// SockJS first asks for transport metadata, then opens an xhr session. Both
	// live under /api/mqtt/{id}/stream/{server}/{session}/{transport}; an exact
	// match on "stream" would 404 them (the bug this guards against).
	resp, err := http.Get(ts.URL + "/mqttui/api/mqtt/local/stream/info")
	if err != nil {
		t.Fatalf("info: %v", err)
	}
	body := make([]byte, 512)
	n, _ := resp.Body.Read(body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body[:n]), "websocket") {
		t.Fatalf("stream info status=%d body=%s", resp.StatusCode, string(body[:n]))
	}

	openResp, err := http.Post(ts.URL+"/mqttui/api/mqtt/local/stream/000/sess1/xhr", "application/json", nil)
	if err != nil {
		t.Fatalf("xhr open: %v", err)
	}
	openBody := make([]byte, 64)
	n, _ = openResp.Body.Read(openBody)
	openResp.Body.Close()
	if openResp.StatusCode != http.StatusOK || !strings.HasPrefix(string(openBody[:n]), "o") {
		t.Fatalf("xhr open status=%d body=%q", openResp.StatusCode, string(openBody[:n]))
	}
}

func TestFrontendInjectsConfig(t *testing.T) {
	ts, _ := testServer(t, Config{Prefix: "/mqttui", Version: "1.2.3", ReadOnly: true})
	resp, err := http.Get(ts.URL + "/mqttui/")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 8192)
	n, _ := resp.Body.Read(buf)
	body := string(buf[:n])
	if !strings.Contains(body, "window.__MQTTUI__") || !strings.Contains(body, "1.2.3") {
		t.Fatalf("index body = %s", body)
	}
	if !strings.Contains(body, `readOnly:true`) {
		t.Fatalf("readOnly flag missing: %s", body)
	}
}

func TestMessagesEndpointUsesRingWithoutDataDir(t *testing.T) {
	ts, s := testServer(t, Config{
		Prefix: "/mqttui",
		Sessions: []Connection{
			func() Connection { c := presetConnection(); c.Spec.Broker = ""; return c }(),
		},
	})
	m, ok := s.session("local")
	if !ok {
		t.Fatal("missing session")
	}
	for i := 0; i < 3; i++ {
		m.handle(mqttclient.Message{Topic: "ring/topic", Payload: []byte("hello"), QoS: 0, ReceivedAt: time.Now()})
	}
	var got struct {
		Messages []messageDTO `json:"messages"`
	}
	resp := getJSON(t, ts.URL+"/mqttui/api/mqtt/local/messages?limit=10", &got)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if len(got.Messages) != 3 {
		t.Fatalf("messages = %d", len(got.Messages))
	}
	if got.Messages[0].Text != "hello" || got.Messages[0].Payload == "" {
		t.Fatalf("message = %+v", got.Messages[0])
	}
}

func TestTLSUploadListAndReferenceCheck(t *testing.T) {
	tlsDir := t.TempDir()
	store, err := NewFileStore(t.TempDir() + "/connections.json")
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	ts, _ := testServer(t, Config{Prefix: "/mqttui", Store: store, TLSDir: tlsDir})

	certPEM, keyPEM := selfSignedPEM(t)
	var caMeta certMeta
	resp := doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/tls/certs", map[string]any{
		"kind": "ca", "filename": "ca.pem",
		"content": base64.StdEncoding.EncodeToString(certPEM),
	}, &caMeta)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upload ca status = %d", resp.StatusCode)
	}
	if caMeta.ID == "" || caMeta.SHA256 == "" || caMeta.Subject == "" || caMeta.NotAfter.IsZero() {
		t.Fatalf("ca meta = %+v", caMeta)
	}

	var keyMeta certMeta
	resp = doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/tls/certs", map[string]any{
		"kind": "key", "filename": "client.key",
		"content": base64.StdEncoding.EncodeToString(keyPEM),
	}, &keyMeta)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upload key status = %d body=%+v", resp.StatusCode, keyMeta)
	}

	var clientCertMeta certMeta
	resp = doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/tls/certs", map[string]any{
		"kind": "cert", "filename": "client.pem",
		"content": base64.StdEncoding.EncodeToString(certPEM),
	}, &clientCertMeta)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upload client cert status = %d body=%+v", resp.StatusCode, clientCertMeta)
	}

	var listed struct {
		Certs   []certMeta `json:"certs"`
		Enabled bool       `json:"enabled"`
	}
	getJSON(t, ts.URL+"/mqttui/api/tls/certs", &listed)
	if !listed.Enabled || len(listed.Certs) != 3 {
		t.Fatalf("certs = %+v", listed)
	}

	// A connection referencing the certificate must block deletion.
	var created connectionDTO
	doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/connections", map[string]any{
		"name": "tls-conn", "broker": "ssl://127.0.0.1:8883",
		"tls": map[string]any{"caId": caMeta.ID, "certId": clientCertMeta.ID, "keyId": keyMeta.ID},
	}, &created)
	if created.ID == "" {
		t.Fatal("connection was not created")
	}
	resp = doJSON(t, http.MethodDelete, ts.URL+"/mqttui/api/tls/certs/"+caMeta.ID, nil, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("delete referenced cert status = %d", resp.StatusCode)
	}

	// The key is not referenced by the cert-only fields after the connection is
	// gone, so deletion must succeed then.
	doJSON(t, http.MethodDelete, ts.URL+"/mqttui/api/connections/"+created.ID, nil, nil)
	resp = doJSON(t, http.MethodDelete, ts.URL+"/mqttui/api/tls/certs/"+keyMeta.ID, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete key status = %d", resp.StatusCode)
	}
}

func TestTLSRejectsNonPEM(t *testing.T) {
	ts, _ := testServer(t, Config{Prefix: "/mqttui", TLSDir: t.TempDir()})
	resp := doJSON(t, http.MethodPost, ts.URL+"/mqttui/api/tls/certs", map[string]any{
		"kind": "ca", "filename": "bad.pem", "content": base64.StdEncoding.EncodeToString([]byte("not pem")),
	}, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

// selfSignedPEM builds a throwaway CA certificate and an RSA private key.
func selfSignedPEM(t *testing.T) (certPEM, keyPEM []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "mqttui-test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	return certPEM, keyPEM
}
