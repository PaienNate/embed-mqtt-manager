package mqttui

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"sync"
)

// tombRange records a deleted range. Like TDengine's tomb file it is a record
// of intent: queries filter it out, and compaction eventually drops blocks that
// are fully covered so the space comes back.
type tombRange struct {
	Kind string `json:"kind"` // "seq" or "ts"
	From int64  `json:"from"`
	To   int64  `json:"to"`
}

type tombIndex struct {
	mu      sync.RWMutex
	path    string
	enabled bool
	ranges  []tombRange
}

func newTombIndex(path string, enabled bool) (*tombIndex, error) {
	t := &tombIndex{path: path, enabled: enabled}
	if !enabled {
		return t, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return t, nil
		}
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 16<<10), 1<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var r tombRange
		if err := json.Unmarshal(line, &r); err != nil {
			break // torn tail after a crash
		}
		t.ranges = append(t.ranges, r)
	}
	return t, sc.Err()
}

func (t *tombIndex) add(r tombRange) error {
	if !t.enabled {
		return nil
	}
	if r.From > r.To {
		r.From, r.To = r.To, r.From
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ranges = append(t.ranges, r)
	f, err := os.OpenFile(t.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	return enc.Encode(r)
}

// blocked reports whether an entry falls into a deleted range.
func (t *tombIndex) blocked(e Entry) bool {
	if !t.enabled {
		return false
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	if len(t.ranges) == 0 {
		return false
	}
	for _, r := range t.ranges {
		switch r.Kind {
		case "ts":
			if e.Ts >= r.From && e.Ts <= r.To {
				return true
			}
		case "seq":
			if int64(e.Seq) >= r.From && int64(e.Seq) <= r.To {
				return true
			}
		}
	}
	return false
}

// coversBlock reports whether every row of a block is deleted.
func (t *tombIndex) coversBlock(m blockMeta) bool {
	if !t.enabled {
		return false
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	if len(t.ranges) == 0 {
		return false
	}
	for _, r := range t.ranges {
		switch r.Kind {
		case "ts":
			if m.MinTs >= r.From && m.MaxTs <= r.To {
				return true
			}
		case "seq":
			if int64(m.MinSeq) >= r.From && int64(m.MaxSeq) <= r.To {
				return true
			}
		}
	}
	return false
}

func (t *tombIndex) reset() error {
	if !t.enabled {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ranges = nil
	if err := os.Remove(t.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (t *tombIndex) count() int {
	if !t.enabled {
		return 0
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	return len(t.ranges)
}
