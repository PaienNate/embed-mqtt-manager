// Command example runs the embedded MQTT console on :8099.
//
// The host owns authentication (the demo uses no middleware so it can be opened
// straight away; see the README for a cookie/session example), injects one
// read-only preset and lets the UI create more connections in a JSON file.
package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/PaienNate/embed-mqtt-manager/mqttui"
	"github.com/PaienNate/embed-mqtt-manager/mqttui/mqttclient"
)

func main() {
	store, err := mqttui.NewFileStore("mqttui-connections.json")
	if err != nil {
		log.Fatalf("store: %v", err)
	}

	cfg := mqttui.Config{
		Prefix:  "/mqttui",
		Version: "dev",
		// Presets are read-only in the UI. Leave Sessions empty to start from
		// an empty list and create connections from the browser.
		Sessions: []mqttui.Connection{{
			ID:      "local",
			Name:    "local broker",
			Enabled: true,
			Spec: mqttclient.Spec{
				Kind:     mqttclient.Kind311,
				Broker:   "tcp://127.0.0.1:1883",
				ClientID: "mqttui-demo",
			},
		}},
		Store: store,
		// Persist messages: WAL -> memtable -> columnar blocks + BRIN index.
		// Set to "" to keep everything in memory only (the default).
		DataDir: "mqttui-data",

		WALSync:            mqttui.WALSyncInterval,
		WALSyncInterval:    200 * time.Millisecond,
		DataMaxBytes:       2 << 30,
		DataMaxAge:         7 * 24 * time.Hour,
		SessionIdleTimeout: 10 * time.Minute,
	}

	mux := http.NewServeMux()
	if err := mqttui.Register(mux, cfg); err != nil {
		log.Fatalf("register: %v", err)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/mqttui/", http.StatusFound)
	})

	addr := os.Getenv("MQTTUI_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8099"
	}
	log.Printf("mqttui listening on http://%s/mqttui/", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}
