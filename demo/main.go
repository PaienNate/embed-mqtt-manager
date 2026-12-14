// Command demo runs the whole stack in one process for a Docker demo:
//
//	embedded mochi-mqtt broker (:1883)
//	embedded MQTT console  (:8099/mqttui/)
//	a demo publisher that keeps writing sample messages
//
// Everything is configurable through environment variables so the container can
// be wired without rebuilding:
//
//	MQTTUI_ADDR        UI listen address        (default 0.0.0.0:8099)
//	MQTT_BROKER_ADDR   broker listen address    (default 0.0.0.0:1883)
//	DATA_DIR           storage + config root    (default ./data)
//	PRESET_BROKER      broker URI shown in UI   (default tcp://127.0.0.1<broker port>)
//	DEMO_PUBLISH       set to 0 to disable the sample publisher
package main

import (
	"fmt"
	"log"
	"math/rand"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"
	mochi "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"

	"github.com/PaienNate/embed-mqtt-manager/mqttui"
	"github.com/PaienNate/embed-mqtt-manager/mqttui/mqttclient"
)

// demoApp owns the synthetic load generator exposed at /demo/load so the UI can
// start a stress run without restarting the container.
type demoApp struct {
	load loadGen
}

func envInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	brokerAddr := env("MQTT_BROKER_ADDR", "0.0.0.0:1883")
	uiAddr := env("MQTTUI_ADDR", "0.0.0.0:8099")
	dataDir := env("DATA_DIR", "./data")
	prefix := env("MQTTUI_PREFIX", "/mqttui")

	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		log.Fatalf("data dir: %v", err)
	}

	// ---- embedded MQTT broker -------------------------------------------
	broker := mochi.New(&mochi.Options{InlineClient: true})
	if err := broker.AddHook(new(auth.AllowHook), nil); err != nil {
		log.Fatalf("broker auth hook: %v", err)
	}
	tcp := listeners.NewTCP(listeners.Config{ID: "tcp", Address: brokerAddr})
	if err := broker.AddListener(tcp); err != nil {
		log.Fatalf("broker listener: %v", err)
	}
	go func() {
		if err := broker.Serve(); err != nil {
			log.Fatalf("broker serve: %v", err)
		}
	}()

	// The UI dials the broker from the same process, so a 0.0.0.0 bind must be
	// translated into a loopback address.
	presetBroker := env("PRESET_BROKER", loopbackURI(tcp.Address()))

	store, err := mqttui.NewFileStore(dataDir + "/connections.json")
	if err != nil {
		log.Fatalf("connection store: %v", err)
	}

	cfg := mqttui.Config{
		Prefix:  prefix,
		Version: "demo",
		Sessions: []mqttui.Connection{{
			ID:      "demo",
			Name:    "built-in broker",
			Enabled: true,
			Subscriptions: []mqttclient.TopicFilter{
				{Topic: "demo/#", QoS: 0},
				{Topic: "v1/#", QoS: 0},
			},
			Spec: mqttclient.Spec{
				Kind:            mqttclient.Kind311,
				Broker:          presetBroker,
				ClientID:        "mqttui-demo",
				KeepAlive:       30 * time.Second,
				ConnectTimeout:  8 * time.Second,
				CleanSession:    true,
				AutoReconnect:   true,
				ReconnectPeriod: 2 * time.Second,
			},
		}},
		Store:   store,
		DataDir: dataDir,

		// A perf demo must be able to store the large payloads under test.
		MaxPayloadBytes: envInt("MAX_PAYLOAD_BYTES", 1<<20),
		MemTableBytes:   int64(envInt("MEM_TABLE_BYTES", 32<<20)),
		BlockMaxRows:    envInt("BLOCK_MAX_ROWS", 2048),
		BlockMaxBytes:   int64(envInt("BLOCK_MAX_BYTES", 8<<20)),
		WALSync:         mqttui.WALSyncInterval,
		WALSyncInterval: 200 * time.Millisecond,
		WALMaxBytes:     int64(envInt("WAL_MAX_BYTES", 128<<20)),
		DataMaxBytes:    int64(envInt("DATA_MAX_BYTES", 512<<20)),
		DataMaxAge:      time.Duration(envInt("DATA_MAX_AGE_MINUTES", 60)) * time.Minute,
		// A demo should not hold a session forever after the browser is closed.
		SessionIdleTimeout: 10 * time.Minute,
	}

	mux := http.NewServeMux()
	if err := mqttui.Register(mux, cfg); err != nil {
		log.Fatalf("register mqttui: %v", err)
	}
	app := &demoApp{}
	app.load.broker = presetBroker
	mux.HandleFunc("/demo/load", app.handleLoad)
	mux.HandleFunc("/demo/info", app.serveLoadInfo)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, prefix+"/", http.StatusFound)
	})

	go func() {
		log.Printf("MQTT UI      http://%s%s/", uiAddr, prefix)
		log.Printf("MQTT broker  %s (UI dials %s)", brokerAddr, presetBroker)
		if err := http.ListenAndServe(uiAddr, mux); err != nil {
			log.Fatalf("ui serve: %v", err)
		}
	}()

	if env("DEMO_PUBLISH", "1") != "0" {
		go runPublisher(presetBroker)
	}

	// Optional headless stress run: LOAD_RATE=3000 LOAD_SMALL_BYTES=1024 ...
	if rate := envInt("LOAD_RATE", 0); rate > 0 {
		loadCfg := loadConfig{
			Rate:       rate,
			SmallBytes: envInt("LOAD_SMALL_BYTES", 1024),
			BigBytes:   envInt("LOAD_BIG_BYTES", 0),
			BigEvery:   envInt("LOAD_BIG_EVERY", 0),
		}
		go func() {
			for i := 0; i < 30; i++ {
				if err := app.load.start(loadCfg); err == nil {
					log.Printf("load generator started: %d msg/s small=%dB big=%dB every=%d", loadCfg.Rate, loadCfg.SmallBytes, loadCfg.BigBytes, loadCfg.BigEvery)
					return
				}
				time.Sleep(time.Second)
			}
			log.Printf("load generator could not start")
		}()
	}
	select {}
}

// loopbackURI turns a listener address into a broker URI the UI can dial.
func loopbackURI(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "tcp://127.0.0.1:1883"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "tcp://" + net.JoinHostPort(host, port)
}

// runPublisher keeps the demo alive with a small amount of traffic so the UI
// has something to show right after the container starts.
func runPublisher(broker string) {
	opts := paho.NewClientOptions().
		AddBroker(broker).
		SetClientID("mqttui-demo-publisher").
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(time.Second).
		SetMaxReconnectInterval(5 * time.Second)
	cli := paho.NewClient(opts)
	for {
		tok := cli.Connect()
		if tok.WaitTimeout(10*time.Second) && tok.Error() == nil {
			break
		}
		log.Printf("demo publisher: waiting for broker at %s", broker)
		time.Sleep(2 * time.Second)
	}
	log.Printf("demo publisher connected to %s", broker)

	// Retained status message so a subscriber sees something immediately.
	cli.Publish("demo/status", 0, true, fmt.Sprintf(`{"online":true,"since":%d}`, time.Now().Unix()))

	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	devices := []string{"sensor-1", "sensor-2", "sensor-3"}
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	n := 0
	for range tick.C {
		n++
		for _, dev := range devices {
			payload := fmt.Sprintf(
				`{"device":%q,"temperature":%.2f,"humidity":%.1f,"ts":%d}`,
				dev, 18+rng.Float64()*8, 40+rng.Float64()*20, time.Now().UnixMilli(),
			)
			cli.Publish("demo/"+dev+"/telemetry", 0, false, payload)
		}
		if n%5 == 0 {
			cli.Publish("demo/notice", 0, false, fmt.Sprintf(`{"msg":"heartbeat","seq":%d}`, n))
		}
		if n%15 == 0 {
			// One binary payload to exercise the base64/hex views.
			cli.Publish("demo/binary", 0, false, []byte{0x00, 0x01, 0x02, 0xFF, 0xFE, 0x7F})
		}
	}
}
