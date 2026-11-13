package mqttui

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"sync"
)

// smaEntry is the precomputed aggregate of one block: how many messages and
// bytes, plus per-topic counters. It mirrors TDengine's SMA (small materialized
// aggregates): the UI can show throughput and top topics without decoding any
// payload.
type smaEntry struct {
	Rows   uint32                `json:"rows"`
	Bytes  uint64                `json:"bytes"`
	MinTs  int64                 `json:"minTs"`
	MaxTs  int64                 `json:"maxTs"`
	Topics map[string]*topicStat `json:"topics"`
}

// smaIndex keeps per-block aggregates in memory, loaded from sma-*.jsonl files.
type smaIndex struct {
	mu      sync.RWMutex
	blocks  map[string][]smaEntry // data file name -> block aggregates (same order as head)
	total   topicStat
	topics  map[string]*topicStat
	minTs   int64
	maxTs   int64
	enabled bool
}

func newSMAIndex(enabled bool) *smaIndex {
	return &smaIndex{
		blocks:  make(map[string][]smaEntry),
		topics:  make(map[string]*topicStat),
		enabled: enabled,
	}
}

// append records the aggregates of one freshly written block.
func (s *smaIndex) append(dataName string, entry smaEntry) {
	if !s.enabled {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blocks[dataName] = append(s.blocks[dataName], entry)
	s.total.Count += uint64(entry.Rows)
	s.total.Bytes += entry.Bytes
	for topic, st := range entry.Topics {
		agg, ok := s.topics[topic]
		if !ok {
			agg = &topicStat{}
			s.topics[topic] = agg
		}
		agg.Count += st.Count
		agg.Bytes += st.Bytes
	}
	if s.minTs == 0 || entry.MinTs < s.minTs {
		s.minTs = entry.MinTs
	}
	if entry.MaxTs > s.maxTs {
		s.maxTs = entry.MaxTs
	}
}

// load reads sma-<n>.jsonl next to the head file. A missing file is not an
// error: older directories simply have no aggregates and fall back to counting
// decoded blocks.
func (s *smaIndex) load(dataName, path string) error {
	if !s.enabled {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer f.Close()

	var entries []smaEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var e smaEntry
		if err := json.Unmarshal(line, &e); err != nil {
			// A torn last line is expected after a crash; stop here.
			break
		}
		entries = append(entries, e)
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if len(entries) == 0 {
		return nil
	}
	s.mu.Lock()
	s.blocks[dataName] = entries
	for _, e := range entries {
		s.total.Count += uint64(e.Rows)
		s.total.Bytes += e.Bytes
		for topic, st := range e.Topics {
			agg, ok := s.topics[topic]
			if !ok {
				agg = &topicStat{}
				s.topics[topic] = agg
			}
			agg.Count += st.Count
			agg.Bytes += st.Bytes
		}
		if s.minTs == 0 || e.MinTs < s.minTs {
			s.minTs = e.MinTs
		}
		if e.MaxTs > s.maxTs {
			s.maxTs = e.MaxTs
		}
	}
	s.mu.Unlock()
	return nil
}

// writeFile writes the aggregates of one data file atomically.
func (s *smaIndex) writeFile(path string, entries []smaEntry) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 64<<10)
	enc := json.NewEncoder(w)
	for _, e := range entries {
		if err := enc.Encode(e); err != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
			return err
		}
	}
	if err := w.Flush(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// drop removes the aggregates belonging to a deleted data file.
func (s *smaIndex) drop(dataName string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.blocks, dataName)
}

// snapshot returns totals and the top topics by message count.
func (s *smaIndex) snapshot(topN int) (topicStat, []topicCount) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]topicCount, 0, len(s.topics))
	for topic, st := range s.topics {
		out = append(out, topicCount{Topic: topic, Count: st.Count, Bytes: st.Bytes})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Topic < out[j].Topic
	})
	if topN > 0 && len(out) > topN {
		out = out[:topN]
	}
	return s.total, out
}

// topicCount is one row of the "top topics" panel.
type topicCount struct {
	Topic string `json:"topic"`
	Count uint64 `json:"count"`
	Bytes uint64 `json:"bytes"`
}
