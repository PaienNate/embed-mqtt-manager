package mqttui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

// Connection sources reported by the API so the UI can hide the editor for
// host injected presets.
const (
	SourcePreset = "preset"
	SourceStore  = "store"
)

// ErrNotFound is returned by a Store for an unknown connection.
var ErrNotFound = errors.New("mqttui: connection not found")

// Store persists connections created from the UI. A host may implement it on
// top of its own database, or use NewFileStore.
type Store interface {
	List(ctx context.Context) ([]Connection, error)
	Get(ctx context.Context, id string) (Connection, error)
	Put(ctx context.Context, c Connection) error
	Delete(ctx context.Context, id string) error
}

// NewFileStore keeps connections in one JSON file with 0600 permissions and
// atomic replacement. Passwords are stored in clear text (like the broker
// configuration itself); they are never returned by the HTTP API.
func NewFileStore(path string) (Store, error) {
	if path == "" {
		return nil, errors.New("mqttui: empty connection store path")
	}
	fs := &fileStore{path: path, items: make(map[string]Connection)}
	if err := fs.load(); err != nil {
		return nil, err
	}
	return fs, nil
}

type fileStore struct {
	mu    sync.Mutex
	path  string
	items map[string]Connection
}

type fileStoreDoc struct {
	Connections []Connection `json:"connections"`
}

func (f *fileStore) load() error {
	data, err := os.ReadFile(f.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if len(data) == 0 {
		return nil
	}
	var doc fileStoreDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("mqttui: parse connection store %s: %w", f.path, err)
	}
	for _, c := range doc.Connections {
		if c.ID == "" {
			continue
		}
		c.Source = SourceStore
		f.items[c.ID] = c
	}
	return nil
}

func (f *fileStore) saveLocked() error {
	doc := fileStoreDoc{Connections: make([]Connection, 0, len(f.items))}
	ids := make([]string, 0, len(f.items))
	for id := range f.items {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		c := f.items[id]
		c.Source = SourceStore
		doc.Connections = append(doc.Connections, c)
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		return err
	}
	tmp := f.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f.path)
}

func (f *fileStore) List(context.Context) ([]Connection, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Connection, 0, len(f.items))
	for _, c := range f.items {
		c.Source = SourceStore
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (f *fileStore) Get(_ context.Context, id string) (Connection, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.items[id]
	if !ok {
		return Connection{}, ErrNotFound
	}
	c.Source = SourceStore
	return c, nil
}

func (f *fileStore) Put(_ context.Context, c Connection) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c.Source = SourceStore
	f.items[c.ID] = c
	return f.saveLocked()
}

func (f *fileStore) Delete(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.items[id]; !ok {
		return ErrNotFound
	}
	delete(f.items, id)
	return f.saveLocked()
}
