package mqttui

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"unicode/utf8"
)

// messageDTO is the wire shape of one stored message. Payload travels as
// base64 so binary messages survive; text is added when the payload is valid
// UTF-8 so the UI can render it without decoding.
type messageDTO struct {
	Seq       uint64 `json:"seq"`
	Ts        int64  `json:"ts"`
	Topic     string `json:"topic"`
	QoS       byte   `json:"qos"`
	Retain    bool   `json:"retain,omitempty"`
	Dup       bool   `json:"dup,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Out       bool   `json:"out,omitempty"`
	Payload   string `json:"payload"`
	Text      string `json:"text,omitempty"`
}

func toDTO(e Entry) messageDTO {
	dto := messageDTO{
		Seq:       e.Seq,
		Ts:        e.Ts,
		Topic:     e.Topic,
		QoS:       e.QoS,
		Retain:    e.Retain,
		Dup:       e.Dup,
		Truncated: e.Truncated,
		Out:       e.Out,
		Payload:   base64.StdEncoding.EncodeToString(e.Payload),
	}
	if utf8.Valid(e.Payload) {
		dto.Text = string(e.Payload)
	}
	return dto
}

// fileSnapshot copies the data file list and each file's block metadata so
// queries do not hold the store lock while decoding blocks (a concurrent
// compaction may drop metas or delete a file; the open fails and the query
// skips that file without racing on f.metas).
func (s *msgStore) fileSnapshot() []*dataFile {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*dataFile, 0, len(s.groups)*2)
	for _, g := range s.groups {
		for _, f := range g.files {
			cp := *f
			cp.metas = append([]blockMeta(nil), f.metas...)
			out = append(out, &cp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

func (s *msgStore) memSnapshot() []Entry { return s.mem.snapshot() }

func readBlockAt(f *dataFile, m blockMeta) ([]Entry, error) {
	fh, err := os.Open(f.path)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	buf := make([]byte, m.Size)
	if _, err := fh.ReadAt(buf, m.Off); err != nil {
		return nil, err
	}
	entries, _, err := decodeBlock(buf, m.Off)
	if err != nil {
		return nil, err
	}
	return entries, nil
}

// After returns up to limit entries with Seq > seq, ascending. Entries still in
// the memtable are appended last because they are the newest.
func (s *msgStore) After(seq uint64, limit int) []Entry {
	if limit <= 0 {
		limit = 200
	}
	out := make([]Entry, 0, limit)
	for _, f := range s.fileSnapshot() {
		for _, m := range f.metas {
			if m.MaxSeq <= seq {
				continue
			}
			entries, err := readBlockAt(f, m)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.Seq <= seq || s.tomb.blocked(e) {
					continue
				}
				out = append(out, e)
				if len(out) >= limit {
					return out
				}
			}
		}
	}
	for _, e := range s.mem.after(seq, limit-len(out)) {
		if s.tomb.blocked(e) {
			continue
		}
		out = append(out, e)
		if len(out) >= limit {
			break
		}
	}
	return out
}

// LastN returns the newest limit entries, ascending.
func (s *msgStore) LastN(limit int) []Entry {
	s.mu.Lock()
	last := s.lastSeq
	s.mu.Unlock()
	return s.Before(last+1, limit)
}

// Before returns up to limit entries with Seq < seq, ascending.
func (s *msgStore) Before(seq uint64, limit int) []Entry {
	if limit <= 0 {
		limit = 200
	}
	rev := make([]Entry, 0, limit)

	memEntries := s.mem.before(seq, limit)
	for i := len(memEntries) - 1; i >= 0 && len(rev) < limit; i-- {
		if s.tomb.blocked(memEntries[i]) {
			continue
		}
		rev = append(rev, memEntries[i])
	}

	files := s.fileSnapshot()
	for fi := len(files) - 1; fi >= 0 && len(rev) < limit; fi-- {
		f := files[fi]
		for mi := len(f.metas) - 1; mi >= 0 && len(rev) < limit; mi-- {
			m := f.metas[mi]
			if m.MinSeq >= seq {
				continue
			}
			entries, err := readBlockAt(f, m)
			if err != nil {
				continue
			}
			for ei := len(entries) - 1; ei >= 0 && len(rev) < limit; ei-- {
				e := entries[ei]
				if e.Seq >= seq || s.tomb.blocked(e) {
					continue
				}
				rev = append(rev, e)
			}
		}
	}

	out := make([]Entry, len(rev))
	for i := range rev {
		out[len(rev)-1-i] = rev[i]
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out
}

// Range returns entries whose timestamp is inside [fromTs, toTs] (either bound
// may be zero), skipping offset rows and returning at most limit.
func (s *msgStore) Range(fromTs, toTs int64, limit, offset int) []Entry {
	if limit <= 0 {
		limit = 200
	}
	out := make([]Entry, 0, limit)
	skip := offset
	appendEntry := func(e Entry) bool {
		if fromTs > 0 && e.Ts < fromTs {
			return true
		}
		if toTs > 0 && e.Ts > toTs {
			return true
		}
		if s.tomb.blocked(e) {
			return true
		}
		if skip > 0 {
			skip--
			return true
		}
		out = append(out, e)
		return len(out) < limit
	}

	for _, f := range s.fileSnapshot() {
		for _, m := range f.metas {
			if !m.overlaps(fromTs, toTs) {
				continue
			}
			entries, err := readBlockAt(f, m)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if !appendEntry(e) {
					return out
				}
			}
		}
	}
	for _, e := range s.memSnapshot() {
		if !appendEntry(e) {
			return out
		}
	}
	return out
}

// Search scans newest-first and returns up to limit matches. Topic and payload
// are matched with a case-insensitive substring test; there is no full-text
// index by design (see KNOWN_ISSUES).
func (s *msgStore) Search(fromTs, toTs int64, topic, payload string, limit int) []Entry {
	if limit <= 0 {
		limit = 200
	}
	topic = strings.ToLower(topic)
	payload = strings.ToLower(payload)
	match := func(e Entry) bool {
		if fromTs > 0 && e.Ts < fromTs {
			return false
		}
		if toTs > 0 && e.Ts > toTs {
			return false
		}
		if topic != "" && !strings.Contains(strings.ToLower(e.Topic), topic) {
			return false
		}
		if payload != "" && !strings.Contains(strings.ToLower(string(e.Payload)), payload) {
			return false
		}
		return !s.tomb.blocked(e)
	}

	out := make([]Entry, 0, limit)
	memEntries := s.memSnapshot()
	for i := len(memEntries) - 1; i >= 0 && len(out) < limit; i-- {
		if match(memEntries[i]) {
			out = append(out, memEntries[i])
		}
	}
	files := s.fileSnapshot()
	for fi := len(files) - 1; fi >= 0 && len(out) < limit; fi-- {
		f := files[fi]
		for mi := len(f.metas) - 1; mi >= 0 && len(out) < limit; mi-- {
			m := f.metas[mi]
			if !m.overlaps(fromTs, toTs) {
				continue
			}
			entries, err := readBlockAt(f, m)
			if err != nil {
				continue
			}
			for ei := len(entries) - 1; ei >= 0 && len(out) < limit; ei-- {
				if match(entries[ei]) {
					out = append(out, entries[ei])
				}
			}
		}
	}
	return out
}

// Export writes entries as newline delimited JSON, ascending by seq.
func (s *msgStore) Export(w io.Writer, fromTs, toTs int64) (int, error) {
	bw := bufio.NewWriterSize(w, 64<<10)
	enc := json.NewEncoder(bw)
	count := 0
	write := func(e Entry) error {
		if fromTs > 0 && e.Ts < fromTs {
			return nil
		}
		if toTs > 0 && e.Ts > toTs {
			return nil
		}
		if s.tomb.blocked(e) {
			return nil
		}
		if err := enc.Encode(toDTO(e)); err != nil {
			return err
		}
		count++
		return nil
	}
	for _, f := range s.fileSnapshot() {
		for _, m := range f.metas {
			if !m.overlaps(fromTs, toTs) {
				continue
			}
			entries, err := readBlockAt(f, m)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if err := write(e); err != nil {
					return count, err
				}
			}
		}
	}
	for _, e := range s.memSnapshot() {
		if err := write(e); err != nil {
			return count, err
		}
	}
	if err := bw.Flush(); err != nil {
		return count, err
	}
	return count, nil
}

// DeleteRange records a tombstone. `all` drops everything instead.
func (s *msgStore) DeleteRange(fromTs, toTs int64) error {
	if fromTs == 0 && toTs == 0 {
		return nil
	}
	if fromTs == 0 {
		fromTs = 1
	}
	if toTs == 0 {
		toTs = 1<<62 - 1
	}
	return s.tomb.add(tombRange{Kind: "ts", From: fromTs, To: toTs})
}

// DeleteAll removes every stored message.
func (s *msgStore) DeleteAll() error { return s.Reset() }

// countAll reports how many rows are addressable (used by tests and status).
func (s *msgStore) countAll() int {
	n := 0
	for _, f := range s.fileSnapshot() {
		for _, m := range f.metas {
			n += int(m.Rows)
		}
	}
	n += len(s.memSnapshot())
	return n
}

// describeRange renders a human readable summary used by logs/tests.
func describeRange(fromTs, toTs int64) string {
	return fmt.Sprintf("[%d,%d]", fromTs, toTs)
}
