package mqttui

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/PaienNate/embed-mqtt-manager/mqttui/mqttclient"
)

// Certificate kinds accepted by the upload endpoint.
const (
	CertKindCA   = "ca"
	CertKindCert = "cert"
	CertKindKey  = "key"
)

// certMeta is everything the UI may see about an uploaded certificate. The
// bytes themselves are never served back, in particular private keys.
type certMeta struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Filename  string    `json:"filename,omitempty"`
	Size      int64     `json:"size"`
	SHA256    string    `json:"sha256"`
	Subject   string    `json:"subject,omitempty"`
	Issuer    string    `json:"issuer,omitempty"`
	NotBefore time.Time `json:"notBefore,omitempty"`
	NotAfter  time.Time `json:"notAfter,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// certStore keeps uploaded PEM material under dir with 0600 files.
type certStore struct {
	mu       sync.Mutex
	dir      string
	index    string
	maxFile  int64
	maxCount int
	items    map[string]certMeta
}

func newCertStore(dir string, maxFile int64, maxCount int) (*certStore, error) {
	c := &certStore{dir: dir, maxFile: maxFile, maxCount: maxCount, items: make(map[string]certMeta)}
	if dir == "" {
		return c, nil
	}
	if maxFile <= 0 {
		c.maxFile = 1 << 20
	}
	if maxCount <= 0 {
		c.maxCount = 50
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	c.index = filepath.Join(dir, "index.json")
	data, err := os.ReadFile(c.index)
	if err == nil && len(data) > 0 {
		var list []certMeta
		if err := json.Unmarshal(data, &list); err != nil {
			return nil, fmt.Errorf("mqttui: parse certificate index: %w", err)
		}
		for _, m := range list {
			c.items[m.ID] = m
		}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return c, nil
}

func (c *certStore) enabled() bool { return c.dir != "" }

func (c *certStore) saveLocked() error {
	if !c.enabled() {
		return nil
	}
	list := make([]certMeta, 0, len(c.items))
	for _, m := range c.items {
		list = append(list, m)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.After(list[j].CreatedAt) })
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.index + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.index)
}

// add validates and stores one uploaded certificate.
func (c *certStore) add(kind, filename string, content []byte) (certMeta, error) {
	if !c.enabled() {
		return certMeta{}, errors.New("mqttui: certificate upload is disabled (no TLSDir)")
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	switch kind {
	case CertKindCA, CertKindCert, CertKindKey:
	default:
		return certMeta{}, fmt.Errorf("mqttui: unknown certificate kind %q", kind)
	}
	if len(content) == 0 {
		return certMeta{}, errors.New("mqttui: empty certificate")
	}
	if int64(len(content)) > c.maxFile {
		return certMeta{}, fmt.Errorf("mqttui: certificate larger than %d bytes", c.maxFile)
	}
	meta, err := describePEM(kind, content)
	if err != nil {
		return certMeta{}, err
	}
	sum := sha256.Sum256(content)
	meta.SHA256 = hex.EncodeToString(sum[:])
	meta.Size = int64(len(content))
	meta.Kind = kind
	meta.Filename = filepath.Base(filename)
	meta.CreatedAt = time.Now()
	meta.ID = fmt.Sprintf("%s-%s", kind, meta.SHA256[:8])

	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.items[meta.ID]; !exists && len(c.items) >= c.maxCount {
		return certMeta{}, fmt.Errorf("mqttui: at most %d certificates may be stored", c.maxCount)
	}
	path := c.path(meta.ID)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		return certMeta{}, err
	}
	c.items[meta.ID] = meta
	if err := c.saveLocked(); err != nil {
		return certMeta{}, err
	}
	return meta, nil
}

// path returns the on-disk path of a stored certificate.
func (c *certStore) path(id string) string { return filepath.Join(c.dir, id+".pem") }

// resolve returns the metadata and path of a stored certificate.
func (c *certStore) resolve(id string) (certMeta, string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m, ok := c.items[id]
	if !ok {
		return certMeta{}, "", false
	}
	return m, c.path(id), true
}

func (c *certStore) list() []certMeta {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]certMeta, 0, len(c.items))
	for _, m := range c.items {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

func (c *certStore) remove(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[id]; !ok {
		return ErrNotFound
	}
	delete(c.items, id)
	if err := os.Remove(c.path(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return c.saveLocked()
}

// referencedBy reports whether any connection refers to a certificate ID.
func (c *certStore) referencedBy(id string, conns []Connection) []string {
	var ids []string
	for _, conn := range conns {
		tls := conn.Spec.TLS
		if tls == nil {
			continue
		}
		if tls.CAID == id || tls.CertID == id || tls.KeyID == id {
			ids = append(ids, conn.ID)
		}
	}
	return ids
}

// describePEM validates the uploaded material and extracts display metadata.
// Encrypted private keys are rejected: the UI cannot supply a passphrase yet.
func describePEM(kind string, content []byte) (certMeta, error) {
	block, _ := pem.Decode(content)
	if block == nil {
		return certMeta{}, errors.New("mqttui: upload is not PEM encoded")
	}
	meta := certMeta{}
	switch kind {
	case CertKindKey:
		if x509.IsEncryptedPEMBlock(block) { //nolint:staticcheck // explicit rejection with a clear message
			return certMeta{}, errors.New("mqttui: encrypted private keys are not supported")
		}
		if _, err := parsePrivateKey(block.Bytes); err != nil {
			return certMeta{}, fmt.Errorf("mqttui: parse private key: %w", err)
		}
	default:
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return certMeta{}, fmt.Errorf("mqttui: parse certificate: %w", err)
		}
		meta.Subject = cert.Subject.String()
		meta.Issuer = cert.Issuer.String()
		meta.NotBefore = cert.NotBefore
		meta.NotAfter = cert.NotAfter
	}
	return meta, nil
}

func parsePrivateKey(der []byte) (any, error) {
	if k, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		return k, nil
	}
	if k, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return k, nil
	}
	return x509.ParseECPrivateKey(der)
}

// loadKeyPair checks that a certificate and key belong together.
func loadKeyPair(certFile, keyFile string) (tls.Certificate, error) {
	return tls.LoadX509KeyPair(certFile, keyFile)
}

// resolveTLSSpec fills the file paths from the certificate IDs and verifies
// that certificate and key belong together.
func (s *server) resolveTLSSpec(spec *mqttclient.Spec) error {
	tls := spec.TLS
	if tls == nil {
		return nil
	}
	fill := func(id, kind string, dst *string) error {
		if id == "" {
			return nil
		}
		meta, path, ok := s.certs.resolve(id)
		if !ok {
			return fmt.Errorf("mqttui: certificate %q not found", id)
		}
		if meta.Kind != kind {
			return fmt.Errorf("mqttui: certificate %q is a %s, not a %s", id, meta.Kind, kind)
		}
		*dst = path
		return nil
	}
	if err := fill(tls.CAID, CertKindCA, &tls.CAFile); err != nil {
		return err
	}
	if err := fill(tls.CertID, CertKindCert, &tls.CertFile); err != nil {
		return err
	}
	if err := fill(tls.KeyID, CertKindKey, &tls.KeyFile); err != nil {
		return err
	}
	if (tls.CertFile == "") != (tls.KeyFile == "") {
		return errors.New("mqttui: client certificate and key must be provided together")
	}
	if tls.CertFile != "" && tls.KeyFile != "" {
		if _, err := loadKeyPair(tls.CertFile, tls.KeyFile); err != nil {
			return fmt.Errorf("mqttui: certificate/key mismatch: %w", err)
		}
	}
	return nil
}
