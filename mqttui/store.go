package mqttui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// storeConfig controls the tiered storage engine. Defaults are deliberately
// conservative: bytes are capped everywhere and retention deletes whole data
// files rather than rewriting them.
type storeConfig struct {
	WALSync         walSyncMode
	WALSyncInterval time.Duration
	WALSegmentBytes int64
	WALRollInterval time.Duration
	WALMaxBytes     int64
	WALMaxAge       time.Duration

	MemTableBytes  int64
	MemTableMaxAge time.Duration

	BlockMaxRows  int
	BlockMaxBytes int64
	BlockMinRows  int

	DataGroupBytes int64
	DataMaxBytes   int64
	DataMaxAge     time.Duration

	SMAEnabled      bool
	TombEnabled     bool
	ReplayOnStart   bool
	CompactInterval time.Duration
}

func defaultStoreConfig() storeConfig {
	return storeConfig{
		WALSync:         walSyncInterval,
		WALSyncInterval: 200 * time.Millisecond,
		WALSegmentBytes: 32 << 20,
		WALRollInterval: time.Hour,
		WALMaxBytes:     256 << 20,
		WALMaxAge:       30 * time.Minute,
		MemTableBytes:   64 << 20,
		MemTableMaxAge:  30 * time.Second,
		BlockMaxRows:    4096,
		BlockMaxBytes:   4 << 20,
		BlockMinRows:    128,
		DataGroupBytes:  512 << 20,
		DataMaxBytes:    2 << 30,
		DataMaxAge:      7 * 24 * time.Hour,
		SMAEnabled:      true,
		TombEnabled:     true,
		ReplayOnStart:   true,
		CompactInterval: 5 * time.Minute,
	}
}

func (c storeConfig) normalize() storeConfig {
	d := defaultStoreConfig()
	if c.WALSyncInterval <= 0 {
		c.WALSyncInterval = d.WALSyncInterval
	}
	if c.WALSegmentBytes <= 0 {
		c.WALSegmentBytes = d.WALSegmentBytes
	}
	if c.WALRollInterval <= 0 {
		c.WALRollInterval = d.WALRollInterval
	}
	if c.WALMaxBytes <= 0 {
		c.WALMaxBytes = d.WALMaxBytes
	}
	if c.WALMaxAge <= 0 {
		c.WALMaxAge = d.WALMaxAge
	}
	if c.MemTableBytes <= 0 {
		c.MemTableBytes = d.MemTableBytes
	}
	if c.MemTableMaxAge <= 0 {
		c.MemTableMaxAge = d.MemTableMaxAge
	}
	if c.BlockMaxRows <= 0 {
		c.BlockMaxRows = d.BlockMaxRows
	}
	if c.BlockMaxBytes <= 0 {
		c.BlockMaxBytes = d.BlockMaxBytes
	}
	if c.BlockMinRows <= 0 {
		c.BlockMinRows = d.BlockMinRows
	}
	if c.DataGroupBytes <= 0 {
		c.DataGroupBytes = d.DataGroupBytes
	}
	if c.DataMaxBytes <= 0 {
		c.DataMaxBytes = d.DataMaxBytes
	}
	if c.DataMaxAge <= 0 {
		c.DataMaxAge = d.DataMaxAge
	}
	if c.CompactInterval <= 0 {
		c.CompactInterval = d.CompactInterval
	}
	return c
}

// dataFile is one immutable columnar block file plus its head/sma indexes.
type dataFile struct {
	group    string
	dir      string
	name     string
	path     string
	headPath string
	smaPath  string
	metas    []blockMeta
	size     int64
	minTs    int64
	maxTs    int64
}

func (f *dataFile) rows() uint64 {
	var n uint64
	for _, m := range f.metas {
		n += uint64(m.Rows)
	}
	return n
}

// dataGroup mirrors TDengine's "file group": data files whose time range is
// contiguous enough to be pruned together.
type dataGroup struct {
	name  string
	dir   string
	files []*dataFile
	bytes int64
	minTs int64
	maxTs int64
}

// msgStore is the per-connection storage engine: WAL -> memtable -> immutable
// columnar blocks with a BRIN style head index, plus sma/tomb sidecars.
type msgStore struct {
	dir string
	cfg storeConfig

	mu      sync.Mutex
	wal     *walWriter
	mem     *memtable
	cpPath  string
	cp      checkpointState
	lastSeq uint64

	groups   []*dataGroup
	active   *dataGroup
	nextFile int

	tomb *tombIndex
	sma  *smaIndex

	degraded    bool
	lastErr     error
	lastCompact time.Time
}

// openStore opens (or creates) the storage engine for one connection.
func openStore(dir string, cfg storeConfig) (*msgStore, error) {
	cfg = cfg.normalize()
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("mqttui: empty storage directory")
	}
	s := &msgStore{
		dir:     dir,
		cfg:     cfg,
		mem:     newMemtable(cfg),
		cpPath:  filepath.Join(dir, "meta", "checkpoint.json"),
		tomb:    nil,
		sma:     newSMAIndex(cfg.SMAEnabled),
		lastSeq: 0,
	}
	for _, d := range []string{"meta", "wal", "data"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return nil, err
		}
	}

	cp, err := readCheckpoint(s.cpPath)
	if err != nil {
		return nil, fmt.Errorf("mqttui: read checkpoint: %w", err)
	}
	s.cp = cp
	s.lastSeq = cp.Seq

	if err := s.loadGroups(); err != nil {
		return nil, err
	}

	s.tomb, err = newTombIndex(filepath.Join(dir, "data", "tomb.jsonl"), cfg.TombEnabled)
	if err != nil {
		return nil, err
	}

	for _, g := range s.groups {
		for _, f := range g.files {
			if err := s.sma.load(f.name, f.smaPath); err != nil {
				return nil, err
			}
		}
	}

	w, err := openWAL(filepath.Join(dir, "wal"), cfg)
	if err != nil {
		return nil, err
	}
	s.wal = w

	if cfg.ReplayOnStart {
		lastSeq, _, rerr := replayWAL(filepath.Join(dir, "wal"), cp, func(e Entry) error {
			s.mem.add(e)
			return nil
		})
		if rerr != nil {
			return nil, fmt.Errorf("mqttui: replay WAL: %w", rerr)
		}
		if lastSeq > s.lastSeq {
			s.lastSeq = lastSeq
		}
	}
	return s, nil
}

// loadGroups scans data/fg-* directories. A data file without a head index is a
// crash orphan (the rename order is data -> head) and is removed.
func (s *msgStore) loadGroups() error {
	dataDir := filepath.Join(s.dir, "data")
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "fg-") {
			continue
		}
		g := &dataGroup{name: e.Name(), dir: filepath.Join(dataDir, e.Name())}
		files, err := os.ReadDir(g.dir)
		if err != nil {
			return err
		}
		names := make([]string, 0, len(files))
		for _, f := range files {
			name := f.Name()
			if strings.HasSuffix(name, ".tmp") {
				_ = os.Remove(filepath.Join(g.dir, name))
				continue
			}
			if strings.HasPrefix(name, "data-") && strings.HasSuffix(name, ".col") {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		for _, name := range names {
			num, ok := parseIndex(name, "data-", ".col")
			if !ok {
				continue
			}
			headPath := filepath.Join(g.dir, fmt.Sprintf(headFilePat, num))
			metas, err := readHead(headPath)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					// orphan data file from an interrupted flush
					_ = os.Remove(filepath.Join(g.dir, name))
					continue
				}
				return err
			}
			if len(metas) == 0 {
				_ = os.Remove(filepath.Join(g.dir, name))
				_ = os.Remove(headPath)
				continue
			}
			df := &dataFile{
				group:    g.name,
				dir:      g.dir,
				name:     name,
				path:     filepath.Join(g.dir, name),
				headPath: headPath,
				smaPath:  filepath.Join(g.dir, fmt.Sprintf(smaFilePat, num)),
				metas:    metas,
			}
			st, serr := os.Stat(df.path)
			if serr != nil {
				return serr
			}
			df.size = st.Size()
			df.minTs, df.maxTs = metas[0].MinTs, metas[0].MaxTs
			for _, m := range metas {
				if m.MinTs < df.minTs {
					df.minTs = m.MinTs
				}
				if m.MaxTs > df.maxTs {
					df.maxTs = m.MaxTs
				}
			}
			g.files = append(g.files, df)
			g.bytes += df.size
			if g.minTs == 0 || df.minTs < g.minTs {
				g.minTs = df.minTs
			}
			if df.maxTs > g.maxTs {
				g.maxTs = df.maxTs
			}
			if num >= s.nextFile {
				s.nextFile = num + 1
			}
		}
		if len(g.files) > 0 {
			s.groups = append(s.groups, g)
		}
	}
	sort.Slice(s.groups, func(i, j int) bool { return s.groups[i].name < s.groups[j].name })
	return nil
}

func parseIndex(name, prefix, suffix string) (int, bool) {
	if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, prefix), suffix))
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// Append assigns the next sequence number, writes the WAL record and buffers the
// entry in the memtable. It seals a block when the memtable is full.
func (s *msgStore) Append(topic string, payload []byte, qos byte, retain, dup bool, ts time.Time, truncated bool) (Entry, error) {
	return s.AppendWithDir(topic, payload, qos, retain, dup, ts, truncated, false)
}

func (s *msgStore) AppendWithDir(topic string, payload []byte, qos byte, retain, dup bool, ts time.Time, truncated, out bool) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	seq := s.lastSeq + 1
	e := Entry{
		Seq:       seq,
		Ts:        ts.UnixNano(),
		Topic:     topic,
		Payload:   payload,
		QoS:       qos,
		Retain:    retain,
		Dup:       dup,
		Truncated: truncated,
		Out:       out,
	}
	if s.wal != nil {
		if _, err := s.wal.append(e); err != nil {
			s.markDegraded(err)
			if serr := s.wal.sync(); serr != nil {
				s.markDegraded(serr)
			}
		}
	}
	s.mem.add(e)
	s.lastSeq = seq

	now := time.Now()
	if s.mem.ready(now) {
		if err := s.flushLocked(false); err != nil {
			return e, err
		}
	}
	if s.wal != nil && s.cfg.WALSync != walSyncAlways {
		if err := s.wal.maybeSync(now); err != nil {
			s.markDegraded(err)
		}
	}
	return e, nil
}

// Tick drives the background work: WAL sync/rotation, sealing a stale memtable,
// retention and compaction. It is called from the connection hub ticker.
func (s *msgStore) Tick(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.wal != nil {
		if err := s.wal.maybeSync(now); err != nil {
			s.markDegraded(err)
		}
		if err := s.wal.rotateIfNeeded(now); err != nil {
			s.markDegraded(err)
		}
	}
	if s.mem.ready(now) {
		if err := s.flushLocked(true); err != nil {
			return err
		}
	}
	if s.lastCompact.IsZero() || now.Sub(s.lastCompact) >= s.cfg.CompactInterval {
		s.compactLocked(now)
		s.lastCompact = now
	}
	return nil
}

// flushLocked turns the memtable into an immutable block. Order matters:
// data -> head -> sma -> checkpoint -> WAL segment removal. A crash before the
// checkpoint update simply replays the WAL again; a crash after it never
// resurrects flushed rows because replay starts at checkpoint.Seq.
func (s *msgStore) flushLocked(force bool) error {
	if s.mem.empty() {
		return nil
	}
	entries := s.mem.drain()
	if len(entries) == 0 {
		return nil
	}
	if !force && len(entries) < s.cfg.BlockMinRows {
		s.mem.restore(entries)
		return nil
	}

	data, meta, err := encodeBlock(entries)
	if err != nil {
		s.mem.restore(entries)
		return err
	}

	g := s.activeGroupLocked()
	if err := os.MkdirAll(g.dir, 0o700); err != nil {
		s.mem.restore(entries)
		return err
	}
	num := s.nextFile
	s.nextFile++

	df := &dataFile{
		group:    g.name,
		dir:      g.dir,
		name:     fmt.Sprintf(dataFilePat, num),
		headPath: filepath.Join(g.dir, fmt.Sprintf(headFilePat, num)),
		smaPath:  filepath.Join(g.dir, fmt.Sprintf(smaFilePat, num)),
	}
	df.path = filepath.Join(g.dir, df.name)
	// The head record must carry the block size: readBlockAt uses it to read
	// exactly one block. encodeBlock leaves Size/Off zero because it does not
	// know where the block will land.
	meta.Off = 0
	meta.Size = int64(len(data))
	df.metas = []blockMeta{meta}
	df.size = int64(len(data))
	df.minTs, df.maxTs = meta.MinTs, meta.MaxTs

	tmp := df.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		s.mem.restore(entries)
		return err
	}
	if err := os.Rename(tmp, df.path); err != nil {
		s.mem.restore(entries)
		return err
	}
	if err := writeHead(df.headPath, df.metas); err != nil {
		s.mem.restore(entries)
		return err
	}

	if s.cfg.SMAEnabled {
		agg := smaEntry{
			Rows:   uint32(len(entries)),
			Bytes:  0,
			MinTs:  meta.MinTs,
			MaxTs:  meta.MaxTs,
			Topics: make(map[string]*topicStat, 8),
		}
		for _, e := range entries {
			agg.Bytes += uint64(len(e.Payload))
			st, ok := agg.Topics[e.Topic]
			if !ok {
				st = &topicStat{}
				agg.Topics[e.Topic] = st
			}
			st.Count++
			st.Bytes += uint64(len(e.Payload))
		}
		if err := s.sma.writeFile(df.smaPath, []smaEntry{agg}); err != nil {
			// Aggregates are derived data: a failed sma write must not lose rows.
			s.markDegraded(err)
		} else {
			s.sma.append(df.name, agg)
		}
	}

	g.files = append(g.files, df)
	g.bytes += df.size
	if g.minTs == 0 || df.minTs < g.minTs {
		g.minTs = df.minTs
	}
	if df.maxTs > g.maxTs {
		g.maxTs = df.maxTs
	}

	last := entries[len(entries)-1]
	pos := walPos{}
	if s.wal != nil {
		pos = s.wal.position()
	}
	s.cp.Seq = last.Seq
	s.cp.Ts = last.Ts
	s.cp.WALSeg = pos.Seg
	s.cp.WALOff = pos.Off
	if err := writeCheckpoint(s.cpPath, s.cp); err != nil {
		s.markDegraded(err)
	} else if s.wal != nil {
		if err := s.wal.removeCovered(s.cp.WALSeg); err != nil {
			s.markDegraded(err)
		}
	}

	s.retentionLocked(time.Now())
	if g.bytes >= s.cfg.DataGroupBytes {
		s.active = nil
	}
	return nil
}

func (s *msgStore) activeGroupLocked() *dataGroup {
	if s.active != nil && s.active.bytes < s.cfg.DataGroupBytes {
		return s.active
	}
	name := fmt.Sprintf("fg-%06d", len(s.groups)+1)
	g := &dataGroup{name: name, dir: filepath.Join(s.dir, "data", name)}
	if err := os.MkdirAll(g.dir, 0o700); err != nil {
		// Fall back to the last group; the write itself will fail if the path is
		// unusable, which is reported by the caller.
		if n := len(s.groups); n > 0 {
			return s.groups[n-1]
		}
	}
	s.groups = append(s.groups, g)
	s.active = g
	return g
}

// retentionLocked drops the oldest data files until both caps hold. A whole
// file is the deletion unit (like TDengine dropping a file group), so this is
// cheap and never rewrites an existing block.
func (s *msgStore) retentionLocked(now time.Time) {
	if len(s.groups) == 0 {
		return
	}
	var total int64
	for _, g := range s.groups {
		total += g.bytes
	}
	cutoff := int64(0)
	if s.cfg.DataMaxAge > 0 {
		cutoff = now.Add(-s.cfg.DataMaxAge).UnixNano()
	}

	for total > s.cfg.DataMaxBytes || cutoff > 0 {
		// find the oldest file across all groups
		var oldest *dataFile
		var oldestGroup *dataGroup
		for _, g := range s.groups {
			for _, f := range g.files {
				if s.isNewestFileLocked(f) {
					continue
				}
				if oldest == nil || f.minTs < oldest.minTs {
					oldest = f
					oldestGroup = g
				}
			}
		}
		if oldest == nil {
			return
		}
		if total <= s.cfg.DataMaxBytes && (cutoff == 0 || oldest.maxTs >= cutoff) {
			return
		}
		s.deleteFileLocked(oldestGroup, oldest)
		total -= oldest.size
	}
}

func (s *msgStore) isNewestFileLocked(f *dataFile) bool {
	for i := len(s.groups) - 1; i >= 0; i-- {
		g := s.groups[i]
		if len(g.files) == 0 {
			continue
		}
		return g.files[len(g.files)-1] == f
	}
	return true
}

func (s *msgStore) deleteFileLocked(g *dataGroup, f *dataFile) {
	_ = os.Remove(f.path)
	_ = os.Remove(f.headPath)
	_ = os.Remove(f.smaPath)
	s.sma.drop(f.name)
	for i, x := range g.files {
		if x == f {
			g.files = append(g.files[:i], g.files[i+1:]...)
			break
		}
	}
	g.bytes -= f.size
	g.minTs, g.maxTs = 0, 0
	for _, x := range g.files {
		if g.minTs == 0 || x.minTs < g.minTs {
			g.minTs = x.minTs
		}
		if x.maxTs > g.maxTs {
			g.maxTs = x.maxTs
		}
	}
	if len(g.files) == 0 {
		_ = os.Remove(g.dir)
		for i, x := range s.groups {
			if x == g {
				s.groups = append(s.groups[:i], s.groups[i+1:]...)
				break
			}
		}
		if s.active == g {
			s.active = nil
		}
	}
}

// compactLocked drops blocks that a tomb range covers completely. Partially
// covered blocks stay readable: queries filter the deleted rows out.
func (s *msgStore) compactLocked(now time.Time) {
	for _, g := range s.groups {
		files := append([]*dataFile(nil), g.files...)
		for _, f := range files {
			if len(f.metas) == 0 {
				continue
			}
			dropped := false
			for _, m := range f.metas {
				if s.tomb.coversBlock(m) {
					dropped = true
					break
				}
			}
			if !dropped {
				continue
			}
			kept := make([]blockMeta, 0, len(f.metas))
			for _, m := range f.metas {
				if s.tomb.coversBlock(m) {
					continue
				}
				kept = append(kept, m)
			}
			f.metas = kept
			if len(kept) == 0 {
				s.deleteFileLocked(g, f)
			}
		}
	}
	s.retentionLocked(now)
}

// Close flushes the memtable, syncs the WAL and releases files.
func (s *msgStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var err error
	if e := s.flushLocked(true); e != nil {
		err = e
	}
	if s.wal != nil {
		if e := s.wal.sync(); e != nil && err == nil {
			err = e
		}
		if e := s.wal.close(); e != nil && err == nil {
			err = e
		}
	}
	if e := writeCheckpoint(s.cpPath, s.cp); e != nil && err == nil {
		err = e
	}
	return err
}

// Reset removes every stored message (memory + WAL + blocks).
func (s *msgStore) Reset() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.wal != nil {
		if err := s.wal.close(); err != nil {
			return err
		}
		s.wal = nil
	}
	_ = s.mem.drain()
	for _, g := range s.groups {
		_ = os.RemoveAll(g.dir)
	}
	s.groups = nil
	s.active = nil
	s.nextFile = 0
	s.lastSeq = 0
	s.cp = checkpointState{}
	if err := s.tomb.reset(); err != nil {
		return err
	}
	_ = os.RemoveAll(filepath.Join(s.dir, "wal"))
	if err := os.MkdirAll(filepath.Join(s.dir, "wal"), 0o700); err != nil {
		return err
	}
	w, err := openWAL(filepath.Join(s.dir, "wal"), s.cfg)
	if err != nil {
		return err
	}
	s.wal = w
	s.sma = newSMAIndex(s.cfg.SMAEnabled)
	s.degraded = false
	s.lastErr = nil
	return writeCheckpoint(s.cpPath, s.cp)
}

func (s *msgStore) markDegraded(err error) {
	if err == nil {
		return
	}
	s.degraded = true
	s.lastErr = err
}

// storeStats is the diagnostic view exposed by /status.
type storeStats struct {
	Files      int          `json:"files"`
	Groups     int          `json:"groups"`
	Bytes      int64        `json:"bytes"`
	MinTs      int64        `json:"minTs"`
	MaxTs      int64        `json:"maxTs"`
	MinSeq     uint64       `json:"minSeq"`
	MaxSeq     uint64       `json:"maxSeq"`
	Rows       uint64       `json:"rows"`
	MemRows    int          `json:"memRows"`
	TombRanges int          `json:"tombRanges"`
	Degraded   bool         `json:"degraded"`
	LastError  string       `json:"lastError,omitempty"`
	Total      topicStat    `json:"total"`
	Topics     []topicCount `json:"topics"`
}

// Stats reports the storage tier state plus aggregates from sma.
func (s *msgStore) Stats(topN int) storeStats {
	s.mu.Lock()
	files := 0
	groups := len(s.groups)
	var bytes int64
	st := storeStats{}
	var rows uint64
	for _, g := range s.groups {
		for _, f := range g.files {
			files++
			bytes += f.size
			rows += f.rows()
		}
	}
	st.Files = files
	st.Groups = groups
	st.Bytes = bytes
	st.MaxSeq = s.lastSeq
	st.MemRows = len(s.mem.snapshot())
	st.TombRanges = s.tomb.count()
	st.Degraded = s.degraded
	if s.lastErr != nil {
		st.LastError = s.lastErr.Error()
	}
	if len(s.groups) > 0 {
		st.MinTs = s.groups[0].minTs
		st.MaxTs = s.groups[len(s.groups)-1].maxTs
	}
	if files > 0 {
		st.Rows = rows
		if m0 := s.groups[0].files[0].metas; len(m0) > 0 {
			st.MinSeq = m0[0].MinSeq
		}
	}
	s.mu.Unlock()

	if s.cfg.SMAEnabled {
		total, topics := s.sma.snapshot(topN)
		st.Total = total
		st.Topics = topics
	}
	return st
}
