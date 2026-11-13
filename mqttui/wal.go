package mqttui

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	walBufSize = 256 << 10
	walFilePat = "wal-%06d.log"
	walDirName = "wal"
)

// walPos is a position inside the WAL: segment number plus byte offset.
type walPos struct {
	Seg int   `json:"seg"`
	Off int64 `json:"off"`
}

// checkpointState records how far the memtable has been flushed to immutable
// blocks. Everything at or below Seq is durable in block files, so the WAL
// segments before (WALSeg, WALOff) can be removed.
type checkpointState struct {
	Seq      uint64    `json:"seq"`
	Ts       int64     `json:"ts"`
	WALSeg   int       `json:"walSeg"`
	WALOff   int64     `json:"walOff"`
	SyncedAt time.Time `json:"syncedAt"`
}

type walWriter struct {
	dir          string
	segmentBytes int64
	rollInterval time.Duration
	syncMode     walSyncMode
	syncInterval time.Duration

	mu       sync.Mutex
	seg      int
	file     *os.File
	bw       *bufio.Writer
	size     int64
	pos      walPos
	openedAt time.Time
	dirty    bool
	lastSync time.Time
}

func walSegmentPath(dir string, seg int) string {
	return filepath.Join(dir, fmt.Sprintf(walFilePat, seg))
}

// listWALSegments returns the segment numbers present on disk, ascending.
func listWALSegments(dir string) ([]int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var segs []int
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, "wal-") || !strings.HasSuffix(name, ".log") {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, "wal-"), ".log"))
		if err != nil {
			continue
		}
		segs = append(segs, n)
	}
	sort.Ints(segs)
	return segs, nil
}

// openWAL opens (or creates) the write-ahead log for appending.
func openWAL(dir string, cfg storeConfig) (*walWriter, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	w := &walWriter{
		dir:          dir,
		segmentBytes: cfg.WALSegmentBytes,
		rollInterval: cfg.WALRollInterval,
		syncMode:     cfg.WALSync,
		syncInterval: cfg.WALSyncInterval,
	}
	if w.segmentBytes <= 0 {
		w.segmentBytes = 32 << 20
	}
	if w.rollInterval <= 0 {
		w.rollInterval = time.Hour
	}
	if w.syncInterval <= 0 {
		w.syncInterval = 200 * time.Millisecond
	}

	segs, err := listWALSegments(dir)
	if err != nil {
		return nil, err
	}
	seg := 1
	if len(segs) > 0 {
		seg = segs[len(segs)-1]
	}
	if err := w.openSegment(seg); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *walWriter) openSegment(seg int) error {
	if w.file != nil {
		_ = w.closeFile()
	}
	f, err := os.OpenFile(walSegmentPath(w.dir, seg), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	w.seg = seg
	w.file = f
	w.bw = bufio.NewWriterSize(f, walBufSize)
	w.size = st.Size()
	w.pos = walPos{Seg: seg, Off: st.Size()}
	w.openedAt = time.Now()
	w.lastSync = time.Now()
	return nil
}

// append writes one record. The returned position is the byte offset of the
// record start, which the store turns into a checkpoint after a flush.
func (w *walWriter) append(e Entry) (walPos, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.file == nil {
		if err := w.openSegment(w.seg); err != nil {
			return walPos{}, err
		}
	}
	buf := encodeWALRecord(nil, e)
	pos := walPos{Seg: w.seg, Off: w.size}
	if _, err := w.bw.Write(buf); err != nil {
		return walPos{}, err
	}
	w.size += int64(len(buf))
	w.pos = walPos{Seg: w.seg, Off: w.size}
	w.dirty = true

	if w.syncMode == walSyncAlways {
		if err := w.flushLocked(); err != nil {
			return walPos{}, err
		}
		if err := w.syncLocked(); err != nil {
			return walPos{}, err
		}
	}
	return pos, nil
}

// maybeSync flushes and fsyncs according to the configured policy.
func (w *walWriter) maybeSync(now time.Time) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.dirty {
		return nil
	}
	if w.syncMode == walSyncNone {
		if !w.dirty {
			return nil
		}
		return w.flushLocked()
	}
	if now.Sub(w.lastSync) < w.syncInterval {
		return nil
	}
	if err := w.flushLocked(); err != nil {
		return err
	}
	return w.syncLocked()
}

// flush forces the buffered writes into the OS.
func (w *walWriter) flush() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.flushLocked()
}

func (w *walWriter) flushLocked() error {
	if w.bw == nil {
		return nil
	}
	if err := w.bw.Flush(); err != nil {
		return err
	}
	w.dirty = false
	return nil
}

func (w *walWriter) sync() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.flushLocked(); err != nil {
		return err
	}
	return w.syncLocked()
}

func (w *walWriter) syncLocked() error {
	if w.file == nil {
		return nil
	}
	if err := w.file.Sync(); err != nil {
		return err
	}
	w.lastSync = time.Now()
	return nil
}

// rotateIfNeeded starts a new segment when the current one exceeded its size
// cap or lived longer than the roll period.
func (w *walWriter) rotateIfNeeded(now time.Time) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	if w.size < w.segmentBytes && now.Sub(w.openedAt) < w.rollInterval {
		return nil
	}
	if err := w.flushLocked(); err != nil {
		return err
	}
	return w.openSegment(w.seg + 1)
}

// position reports the current end-of-log position.
func (w *walWriter) position() walPos {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.pos
}

func (w *walWriter) close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.flushLocked()
	if serr := w.file.Sync(); err == nil {
		err = serr
	}
	if cerr := w.file.Close(); err == nil {
		err = cerr
	}
	w.file = nil
	w.bw = nil
	return err
}

func (w *walWriter) closeFile() error {
	if w.file == nil {
		return nil
	}
	if err := w.flushLocked(); err != nil {
		_ = w.file.Close()
		w.file = nil
		w.bw = nil
		return err
	}
	err := w.file.Close()
	w.file = nil
	w.bw = nil
	return err
}

// removeCovered deletes segments that are entirely behind the checkpoint. The
// segment holding the checkpoint position is kept.
func (w *walWriter) removeCovered(checkpointSeg int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	segs, err := listWALSegments(w.dir)
	if err != nil {
		return err
	}
	for _, seg := range segs {
		if seg >= checkpointSeg || seg == w.seg {
			continue
		}
		if err := os.Remove(walSegmentPath(w.dir, seg)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// replayWAL feeds every record after the checkpoint into feed and returns the
// last durable position. A torn or corrupt tail is truncated: the file is cut
// back to the last good record and later segments are ignored (never appended
// to), which keeps a crashed process from resurrecting half records.
func replayWAL(dir string, cp checkpointState, feed func(Entry) error) (uint64, walPos, error) {
	segs, err := listWALSegments(dir)
	if err != nil {
		return cp.Seq, walPos{Seg: 1}, err
	}
	lastSeq := cp.Seq
	lastPos := walPos{Seg: cp.WALSeg, Off: cp.WALOff}
	if lastPos.Seg <= 0 {
		lastPos.Seg = 1
	}
	if len(segs) == 0 {
		return lastSeq, lastPos, nil
	}

	for _, seg := range segs {
		if seg < cp.WALSeg {
			continue
		}
		path := walSegmentPath(dir, seg)
		f, err := os.OpenFile(path, os.O_RDWR, 0o600)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return lastSeq, lastPos, err
		}
		if seg == cp.WALSeg && cp.WALOff > 0 {
			if _, err := f.Seek(cp.WALOff, io.SeekStart); err != nil {
				_ = f.Close()
				return lastSeq, lastPos, err
			}
		}
		offset, ok := int64(0), true
		if seg == cp.WALSeg && cp.WALOff > 0 {
			offset = cp.WALOff
		}
		br := bufio.NewReaderSize(f, walBufSize)
		for {
			rec, rerr := readRecord(br)
			if rerr != nil {
				if errors.Is(rerr, io.EOF) {
					break
				}
				// Torn tail: cut the file at the last good record and stop
				// replaying this and any later segment.
				if terr := f.Truncate(offset); terr != nil {
					_ = f.Close()
					return lastSeq, lastPos, terr
				}
				ok = false
				break
			}
			offset += int64(len(rec.buf))
			if rec.entry.Seq <= cp.Seq {
				continue
			}
			if err := feed(rec.entry); err != nil {
				_ = f.Close()
				return lastSeq, lastPos, err
			}
			lastSeq = rec.entry.Seq
			lastPos = walPos{Seg: seg, Off: offset}
		}
		if !ok {
			_ = f.Close()
			return lastSeq, lastPos, nil
		}
		lastPos = walPos{Seg: seg, Off: offset}
		_ = f.Close()
	}
	return lastSeq, lastPos, nil
}

type walRecord struct {
	entry Entry
	buf   []byte
}

// readRecord reads exactly one record from r.
func readRecord(r *bufio.Reader) (walRecord, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return walRecord{}, err
	}
	total := int(uint32(hdr[0]) | uint32(hdr[1])<<8 | uint32(hdr[2])<<16 | uint32(hdr[3])<<24)
	if total < walRecordHeader || total > 64<<20 {
		return walRecord{}, errBadRecord
	}
	buf := make([]byte, total)
	copy(buf[:4], hdr[:])
	if _, err := io.ReadFull(r, buf[4:]); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
			return walRecord{}, errBadRecord
		}
		return walRecord{}, err
	}
	entry, _, err := decodeWALRecord(buf)
	if err != nil {
		return walRecord{}, err
	}
	return walRecord{entry: entry, buf: buf}, nil
}

// readCheckpoint loads checkpoint.json, returning a zero checkpoint when the
// file does not exist yet (fresh directory).
func readCheckpoint(path string) (checkpointState, error) {
	var cp checkpointState
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cp, nil
		}
		return cp, err
	}
	if len(data) == 0 {
		return cp, nil
	}
	if err := json.Unmarshal(data, &cp); err != nil {
		return checkpointState{}, err
	}
	return cp, nil
}

// writeCheckpoint atomically replaces checkpoint.json.
func writeCheckpoint(path string, cp checkpointState) error {
	cp.SyncedAt = time.Now()
	data, err := json.Marshal(cp)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
