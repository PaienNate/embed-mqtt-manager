package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
)

// loadConfig describes the synthetic traffic used to stress the console.
type loadConfig struct {
	Rate       int `json:"rate"`       // messages per second
	SmallBytes int `json:"smallBytes"` // size of a normal JSON payload
	BigBytes   int `json:"bigBytes"`   // size of the periodic large payload (0 = never)
	BigEvery   int `json:"bigEvery"`   // one big payload every N messages
}

// loadGen publishes synthetic messages through one extra MQTT client.
type loadGen struct {
	broker string

	mu      sync.Mutex
	cancel  chan struct{}
	cfg     loadConfig
	started time.Time

	published atomic.Uint64
	bytes     atomic.Uint64
	errors    atomic.Uint64
}

func (l *loadGen) status() map[string]any {
	l.mu.Lock()
	cfg := l.cfg
	running := l.cancel != nil
	l.mu.Unlock()
	return map[string]any{
		"running":   running,
		"config":    cfg,
		"published": l.published.Load(),
		"bytes":     l.bytes.Load(),
		"errors":    l.errors.Load(),
		"startedAt": l.started,
	}
}

func (l *loadGen) stop() {
	l.mu.Lock()
	if l.cancel != nil {
		close(l.cancel)
		l.cancel = nil
	}
	l.mu.Unlock()
}

func (l *loadGen) start(cfg loadConfig) error {
	if cfg.Rate <= 0 {
		l.stop()
		return nil
	}
	if cfg.SmallBytes <= 0 {
		cfg.SmallBytes = 1024
	}
	if cfg.BigEvery < 0 {
		cfg.BigEvery = 0
	}
	l.stop()

	opts := paho.NewClientOptions().
		AddBroker(l.broker).
		SetClientID(fmt.Sprintf("mqttui-load-%d", time.Now().UnixNano()%100000)).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(time.Second).
		SetOrderMatters(false)
	client := paho.NewClient(opts)
	tok := client.Connect()
	if !tok.WaitTimeout(10*time.Second) || tok.Error() != nil {
		return fmt.Errorf("load publisher could not connect: %v", tok.Error())
	}

	stop := make(chan struct{})
	l.mu.Lock()
	l.cfg = cfg
	l.cancel = stop
	l.started = time.Now()
	l.mu.Unlock()
	l.published.Store(0)
	l.bytes.Store(0)
	l.errors.Store(0)

	go l.run(client, cfg, stop)
	return nil
}

func (l *loadGen) run(client paho.Client, cfg loadConfig, stop chan struct{}) {
	defer client.Disconnect(100)

	// Pre-build payloads per device so the generator spends its time publishing,
	// not serialising the same JSON over and over.
	devices := 20
	small := make([][]byte, devices)
	big := make([][]byte, devices)
	for i := 0; i < devices; i++ {
		small[i] = makePayload(fmt.Sprintf("dev-%02d", i), cfg.SmallBytes)
		if cfg.BigBytes > 0 {
			big[i] = makePayload(fmt.Sprintf("dev-%02d", i), cfg.BigBytes)
		}
	}

	// 10ms slices: at 3k/s that is 30 messages per tick.
	tick := 10 * time.Millisecond
	perTick := cfg.Rate / 100
	if perTick < 1 {
		perTick = 1
	}
	ticker := time.NewTicker(tick)
	defer ticker.Stop()

	n := 0
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
		for i := 0; i < perTick; i++ {
			n++
			dev := n % devices
			topic := fmt.Sprintf("v1/%s/site-%d/%s/data", fmt.Sprintf("dev-%02d", dev), n%4, []string{"telemetry", "status"}[n%2])
			payload := small[dev]
			if cfg.BigBytes > 0 && cfg.BigEvery > 0 && n%cfg.BigEvery == 0 {
				payload = big[dev]
			}
			tok := client.Publish(topic, 0, false, payload)
			if !tok.WaitTimeout(2*time.Second) || tok.Error() != nil {
				l.errors.Add(1)
				continue
			}
			l.published.Add(1)
			l.bytes.Add(uint64(len(payload)))
		}
	}
}

// makePayload builds a JSON object padded with a data field of roughly size
// bytes, which is representative of the real payloads the console must render.
func makePayload(device string, size int) []byte {
	prefix := fmt.Sprintf(`{"device":%q,"ts":%d,"data":"`, device, time.Now().UnixMilli())
	const suffix = `"}`
	pad := size - len(prefix) - len(suffix)
	if pad < 0 {
		pad = 0
	}
	out := make([]byte, 0, len(prefix)+pad+len(suffix))
	out = append(out, prefix...)
	for i := 0; i < pad; i++ {
		out = append(out, byte('a'+i%26))
	}
	out = append(out, suffix...)
	return out
}

func (a *demoApp) handleLoad(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	switch r.Method {
	case http.MethodGet:
		_ = json.NewEncoder(w).Encode(a.load.status())
	case http.MethodDelete:
		a.load.stop()
		_ = json.NewEncoder(w).Encode(map[string]any{"running": false})
	case http.MethodPost:
		var cfg loadConfig
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := a.load.start(cfg); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		log.Printf("load generator: rate=%d/s small=%dB big=%dB every=%d", cfg.Rate, cfg.SmallBytes, cfg.BigBytes, cfg.BigEvery)
		_ = json.NewEncoder(w).Encode(a.load.status())
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *demoApp) serveLoadInfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"enabled": true,
		"hint":    "POST {rate,smallBytes,bigBytes,bigEvery} to start, DELETE to stop, GET for status",
	})
}
