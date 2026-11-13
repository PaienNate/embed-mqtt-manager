package mqttui

import (
	"sync"
	"time"
)

// memtable is the bounded, ordered buffer between the WAL and immutable
// blocks. It mirrors TDengine's memory pool: writes land here first, a
// background seal (driven by the hub tick) turns full memtables into blocks,
// and only then is the WAL allowed to forget the records.
type memtable struct {
	mu      sync.Mutex
	entries []Entry
	bytes   int64
	opened  time.Time

	maxBytes  int64
	maxAge    time.Duration
	maxRows   int
	rowBudget int64

	topics map[string]*topicStat
	total  topicStat
}

type topicStat struct {
	Count uint64 `json:"n"`
	Bytes uint64 `json:"b"`
}

func newMemtable(cfg storeConfig) *memtable {
	m := &memtable{
		maxBytes: cfg.MemTableBytes,
		maxAge:   cfg.MemTableMaxAge,
		maxRows:  cfg.BlockMaxRows,
		opened:   time.Now(),
		topics:   make(map[string]*topicStat, 32),
	}
	if m.maxBytes <= 0 {
		m.maxBytes = 64 << 20
	}
	if m.maxAge <= 0 {
		m.maxAge = 30 * time.Second
	}
	if m.maxRows <= 0 {
		m.maxRows = 4096
	}
	return m
}

func (m *memtable) add(e Entry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = append(m.entries, e)
	m.bytes += int64(len(e.Topic) + len(e.Payload) + 40)
	st, ok := m.topics[e.Topic]
	if !ok {
		st = &topicStat{}
		m.topics[e.Topic] = st
	}
	st.Count++
	st.Bytes += uint64(len(e.Payload))
	m.total.Count++
	m.total.Bytes += uint64(len(e.Payload))
}

// ready reports whether the memtable should be sealed into a block.
func (m *memtable) ready(now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.entries) == 0 {
		return false
	}
	if len(m.entries) >= m.maxRows || m.bytes >= m.maxBytes {
		return true
	}
	return now.Sub(m.opened) >= m.maxAge
}

func (m *memtable) drain() []Entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.entries
	m.entries = nil
	m.bytes = 0
	m.topics = make(map[string]*topicStat, 32)
	m.total = topicStat{}
	m.opened = time.Now()
	return out
}

// restore puts entries back after a flush was declined (too small to be worth a
// block). Order is preserved because drain returns the whole buffer.
func (m *memtable) restore(entries []Entry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = append(entries, m.entries...)
	for _, e := range entries {
		m.bytes += int64(len(e.Topic) + len(e.Payload) + 40)
		st, ok := m.topics[e.Topic]
		if !ok {
			st = &topicStat{}
			m.topics[e.Topic] = st
		}
		st.Count++
		st.Bytes += uint64(len(e.Payload))
		m.total.Count++
		m.total.Bytes += uint64(len(e.Payload))
	}
}

func (m *memtable) empty() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.entries) == 0
}

// snapshot returns the buffered entries (ascending seq) without clearing them.
func (m *memtable) snapshot() []Entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Entry, len(m.entries))
	copy(out, m.entries)
	return out
}

// after returns up to limit entries with Seq > seq, ascending.
func (m *memtable) after(seq uint64, limit int) []Entry {
	snap := m.snapshot()
	idx := 0
	for idx < len(snap) && snap[idx].Seq <= seq {
		idx++
	}
	if idx >= len(snap) {
		return nil
	}
	end := len(snap)
	if limit > 0 && end-idx > limit {
		end = idx + limit
	}
	out := make([]Entry, end-idx)
	copy(out, snap[idx:end])
	return out
}

// before returns up to limit entries with Seq < seq, ascending.
func (m *memtable) before(seq uint64, limit int) []Entry {
	snap := m.snapshot()
	end := 0
	for end < len(snap) && snap[end].Seq < seq {
		end++
	}
	if end == 0 {
		return nil
	}
	start := 0
	if limit > 0 && end > limit {
		start = end - limit
	}
	out := make([]Entry, end-start)
	copy(out, snap[start:end])
	return out
}

func (m *memtable) inRange(fromTs, toTs int64) []Entry {
	snap := m.snapshot()
	out := make([]Entry, 0, len(snap))
	for _, e := range snap {
		if fromTs > 0 && e.Ts < fromTs {
			continue
		}
		if toTs > 0 && e.Ts > toTs {
			continue
		}
		out = append(out, e)
	}
	return out
}

// totals returns the aggregated counters since the last seal.
func (m *memtable) totals() (topicStat, map[string]*topicStat) {
	m.mu.Lock()
	defer m.mu.Unlock()
	topics := make(map[string]*topicStat, len(m.topics))
	for k, v := range m.topics {
		cp := *v
		topics[k] = &cp
	}
	return m.total, topics
}
