// Package mqttclient is the leaf interface package for mqttui.
//
// The core mqttui package only depends on these types, never on a concrete
// MQTT library, so protocol adapters (currently paho.mqtt.golang for MQTT
// 3.1/3.1.1, later a MQTT 5.0 adapter) can live in their own sub packages
// without creating an import cycle. The pattern mirrors redisui/redisclient.
package mqttclient

import (
	"context"
	"errors"
	"time"
)

// Kind identifies the protocol version an adapter speaks. Kind5 is reserved
// for a future paho.golang based adapter; the MQTT 3.1.1 adapter ignores it.
type Kind uint8

const (
	// Kind311 is MQTT 3.1 / 3.1.1 (paho.mqtt.golang).
	Kind311 Kind = iota + 1
	// Kind5 is MQTT 5.0 (reserved).
	Kind5
)

// ErrUnsupported reports a capability an adapter does not implement.
var ErrUnsupported = errors.New("mqttui: operation not supported by adapter")

// TLSSpec describes transport security for one session.
//
// CAID/CertID/KeyID reference certificates uploaded through the mqttui HTTP
// API; mqttui resolves them to absolute paths before calling a Factory. A host
// that injects its own connection presets may set the *File fields directly.
type TLSSpec struct {
	CAID   string `json:"caId,omitempty"`
	CertID string `json:"certId,omitempty"`
	KeyID  string `json:"keyId,omitempty"`

	CAFile   string `json:"-"`
	CertFile string `json:"-"`
	KeyFile  string `json:"-"`

	InsecureSkipVerify bool     `json:"insecureSkipVerify,omitempty"`
	ServerName         string   `json:"serverName,omitempty"`
	ALPN               []string `json:"alpn,omitempty"`
}

// Will is the MQTT last-will message.
type Will struct {
	Topic   string `json:"topic"`
	Payload string `json:"payload,omitempty"`
	QoS     byte   `json:"qos"`
	Retain  bool   `json:"retain"`
}

// V5Spec is reserved for MQTT 5 connect properties. The 3.1.1 adapter
// validates that it is nil rather than silently ignoring it.
type V5Spec struct {
	SessionExpiryInterval *uint32
	ReceiveMaximum        *uint16
	MaximumPacketSize     *uint32
	TopicAliasMaximum     *uint16
	UserProperties        map[string]string
}

// Spec is everything needed to open one broker session.
type Spec struct {
	Kind   Kind   `json:"kind"`
	Broker string `json:"broker"` // tcp://host:1883 | ssl://host:8883 | ws:// | wss://

	ClientID string `json:"clientId,omitempty"`
	// ClientIDWithTime appends a unix timestamp to the client id on connect, so
	// two windows do not fight over the same broker session.
	ClientIDWithTime bool   `json:"clientIdWithTime,omitempty"`
	Username         string `json:"username,omitempty"`
	Password         string `json:"password,omitempty"`

	KeepAlive       time.Duration `json:"keepAlive,omitempty"`
	ConnectTimeout  time.Duration `json:"connectTimeout,omitempty"`
	CleanSession    bool          `json:"cleanSession"`
	AutoReconnect   bool          `json:"autoReconnect"`
	ReconnectPeriod time.Duration `json:"reconnectPeriod,omitempty"`
	// MaxReconnectAttempts caps automatic reconnects (0 = unlimited).
	MaxReconnectAttempts int `json:"maxReconnectAttempts,omitempty"`
	// DisableAutoResub turns off re-applying subscriptions after a reconnect.
	DisableAutoResub bool `json:"disableAutoResub,omitempty"`

	TLS  *TLSSpec `json:"tls,omitempty"`
	Will *Will    `json:"will,omitempty"`
	V5   *V5Spec  `json:"v5,omitempty"`
}

// TopicFilter is one subscription.
type TopicFilter struct {
	Topic string `json:"topic"`
	QoS   byte   `json:"qos"`
}

// Message is one received message.
type Message struct {
	Topic      string    `json:"topic"`
	Payload    []byte    `json:"payload"`
	QoS        byte      `json:"qos"`
	Retain     bool      `json:"retain"`
	Dup        bool      `json:"dup"`
	Out        bool      `json:"out,omitempty"`
	ReceivedAt time.Time `json:"receivedAt"`
}

// Callbacks are invoked from the adapter's goroutines. They must not block:
// the 3.1.1 adapter calls them on paho's delivery client, so blocking there
// stalls QoS acknowledgements.
type Callbacks struct {
	OnConnected      func()
	OnConnectionLost func(error)
	OnReconnecting   func(error)
	OnMessage        func(Message)
}

// Session is one live MQTT session.
type Session interface {
	Kind() Kind
	Connect(ctx context.Context) error
	Disconnect(ctx context.Context) error
	Subscribe(ctx context.Context, filters []TopicFilter) error
	Unsubscribe(ctx context.Context, topics []string) error
	Publish(ctx context.Context, topic string, payload []byte, qos byte, retain bool) error
	Subscriptions() []TopicFilter
	Close() error
}

// Factory opens sessions for the core package.
type Factory interface {
	Open(spec Spec, cb Callbacks) (Session, error)
}
