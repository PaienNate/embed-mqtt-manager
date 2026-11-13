package mqttui

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testStoreConfig(t *testing.T) storeConfig {
	t.Helper()
	cfg := defaultStoreConfig()
	cfg.WALSync = walSyncAlways
	cfg.BlockMaxRows = 4
	cfg.BlockMinRows = 1
	cfg.MemTableMaxAge = time.Hour // do not flush on age, only on size
	cfg.SMAEnabled = true
	cfg.TombEnabled = true
	return cfg
}

// appendN writes n messages with timestamps close to now so that neither the
// age based retention nor the WAL age cap kicks in during the test. It returns
// the base time (message i is base+i seconds).
func appendN(t *testing.T, st *msgStore, n int, prefix string) time.Time {
	t.Helper()
	base := time.Now().Add(-time.Minute)
	for i := 0; i < n; i++ {
		ts := base.Add(time.Duration(i) * time.Second)
		if _, err := st.Append(fmt.Sprintf("%s/%d", prefix, i), []byte(fmt.Sprintf("payload-%d", i)), 1, false, false, ts, false); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	return base
}

func seqs(entries []Entry) []uint64 {
	out := make([]uint64, len(entries))
	for i, e := range entries {
		out[i] = e.Seq
	}
	return out
}

func TestWALRecordRoundTrip(t *testing.T) {
	in := Entry{Seq: 7, Ts: 12345, Topic: "a/b", Payload: []byte("hello"), QoS: 1, Retain: true, Dup: true, Truncated: true}
	buf := encodeWALRecord(nil, in)
	if len(buf) != walRecordHeader+len(in.Topic)+len(in.Payload) {
		t.Fatalf("record length = %d", len(buf))
	}
	out, n, err := decodeWALRecord(buf)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if n != len(buf) {
		t.Fatalf("consumed %d, want %d", n, len(buf))
	}
	if out.Seq != in.Seq || out.Ts != in.Ts || out.Topic != in.Topic || string(out.Payload) != string(in.Payload) ||
		out.QoS != in.QoS || !out.Retain || !out.Dup || !out.Truncated {
		t.Fatalf("round trip mismatch: %+v", out)
	}
	// Corrupt one byte and expect a hard failure so replay can truncate.
	buf[10] ^= 0xFF
	if _, _, err := decodeWALRecord(buf); err == nil {
		t.Fatal("expected a checksum error")
	}
}

func TestBlockEncodeDecode(t *testing.T) {
	entries := []Entry{
		{Seq: 1, Ts: 100, Topic: "a/b", Payload: []byte("one")},
		{Seq: 2, Ts: 200, Topic: "a/c", Payload: []byte{0x00, 0xFF, 0x10}},
		{Seq: 3, Ts: 300, Topic: "a/b", Payload: nil, Retain: true},
	}
	data, meta, err := encodeBlock(entries)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if meta.Rows != 3 || meta.MinSeq != 1 || meta.MaxSeq != 3 || meta.MinTs != 100 || meta.MaxTs != 300 {
		t.Fatalf("meta = %+v", meta)
	}
	out, gotMeta, err := decodeBlock(data, 0)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if gotMeta.Rows != meta.Rows || gotMeta.MaxSeq != meta.MaxSeq {
		t.Fatalf("decoded meta = %+v", gotMeta)
	}
	if len(out) != 3 {
		t.Fatalf("decoded %d rows", len(out))
	}
	if out[1].Topic != "a/c" || !bytes.Equal(out[1].Payload, entries[1].Payload) {
		t.Fatalf("row 1 = %+v", out[1])
	}
	if !out[2].Retain || len(out[2].Payload) != 0 {
		t.Fatalf("row 2 = %+v", out[2])
	}
	// Flip a payload byte: CRC must catch it.
	data[len(data)-1] ^= 0x01
	if _, _, err := decodeBlock(data, 0); err == nil {
		t.Fatal("expected a block checksum error")
	}
}

func TestHeadIndexRoundTrip(t *testing.T) {
	dir := t.TempDir()
	metas := []blockMeta{
		{MinTs: 10, MaxTs: 20, MinSeq: 1, MaxSeq: 4, Off: 0, Size: 100, Rows: 4},
		{MinTs: 30, MaxTs: 40, MinSeq: 5, MaxSeq: 8, Off: 100, Size: 100, Rows: 4},
		{MinTs: 50, MaxTs: 60, MinSeq: 9, MaxSeq: 12, Off: 200, Size: 100, Rows: 4},
	}
	path := filepath.Join(dir, "head.idx")
	if err := writeHead(path, metas); err != nil {
		t.Fatalf("writeHead: %v", err)
	}
	got, err := readHead(path)
	if err != nil {
		t.Fatalf("readHead: %v", err)
	}
	if len(got) != 3 || got[1].MinTs != 30 || got[2].Off != 200 {
		t.Fatalf("readHead = %+v", got)
	}
	if idx := searchHeadTS(got, 35); idx != 1 {
		t.Fatalf("searchHeadTS(35) = %d", idx)
	}
	if idx := searchHeadSeq(got, 9); idx != 2 {
		t.Fatalf("searchHeadSeq(9) = %d", idx)
	}
}

func TestStoreAppendFlushQuery(t *testing.T) {
	dir := t.TempDir()
	cfg := testStoreConfig(t)
	st, err := openStore(dir, cfg)
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	base := appendN(t, st, 10, "t")

	if got := len(st.memSnapshot()); got != 2 {
		t.Fatalf("memtable rows = %d, want 2 (8 flushed in two blocks)", got)
	}

	if got := seqs(st.LastN(3)); fmt.Sprint(got) != "[8 9 10]" {
		t.Fatalf("LastN(3) = %v", got)
	}
	if got := seqs(st.Before(6, 3)); fmt.Sprint(got) != "[3 4 5]" {
		t.Fatalf("Before(6,3) = %v", got)
	}
	if got := seqs(st.After(8, 10)); fmt.Sprint(got) != "[9 10]" {
		t.Fatalf("After(8,10) = %v", got)
	}

	// Range by timestamp covers messages i=2..5, i.e. seq 3..6.
	rng := st.Range(base.Add(2*time.Second).UnixNano(), base.Add(5*time.Second).UnixNano(), 100, 0)
	if got := seqs(rng); fmt.Sprint(got) != "[3 4 5 6]" {
		t.Fatalf("Range = %v", got)
	}

	hits := st.Search(0, 0, "t/9", "", 10)
	if len(hits) != 1 || hits[0].Seq != 10 {
		t.Fatalf("Search = %v", seqs(hits))
	}

	var ndjson bytes.Buffer
	n, err := st.Export(&ndjson, 0, 0)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if n != 10 {
		t.Fatalf("exported %d rows", n)
	}
	lines := strings.Count(strings.TrimRight(ndjson.String(), "\n"), "\n") + 1
	if lines != 10 {
		t.Fatalf("export lines = %d", lines)
	}
	var first messageDTO
	if err := json.Unmarshal([]byte(strings.Split(strings.TrimRight(ndjson.String(), "\n"), "\n")[0]), &first); err != nil {
		t.Fatalf("export line: %v", err)
	}
	if first.Seq != 1 || first.Topic != "t/0" || first.Text != "payload-0" {
		t.Fatalf("first export row = %+v", first)
	}

	stats := st.Stats(5)
	if stats.MaxSeq != 10 || stats.Rows != 8 || stats.MemRows != 2 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.Total.Count != 8 {
		t.Fatalf("sma total = %+v", stats.Total)
	}

	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Reopen: the memtable is flushed by Close, so all ten rows must be readable.
	st2, err := openStore(dir, cfg)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st2.Close()
	if got := seqs(st2.LastN(10)); fmt.Sprint(got) != "[1 2 3 4 5 6 7 8 9 10]" {
		t.Fatalf("LastN after reopen = %v", got)
	}
	if got := st2.Stats(1).MaxSeq; got != 10 {
		t.Fatalf("lastSeq after reopen = %d", got)
	}
}

func TestStoreReplaysUnflushedWAL(t *testing.T) {
	dir := t.TempDir()
	cfg := testStoreConfig(t)
	cfg.BlockMaxRows = 1000 // keep everything in the memtable
	cfg.MemTableMaxAge = time.Hour

	st, err := openStore(dir, cfg)
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	appendN(t, st, 5, "r")
	if err := st.wal.sync(); err != nil {
		t.Fatalf("wal sync: %v", err)
	}
	// Simulate a crash: no Close, no block flush.
	if err := st.wal.close(); err != nil {
		t.Fatalf("wal close: %v", err)
	}

	st2, err := openStore(dir, cfg)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st2.Close()
	if got := seqs(st2.LastN(10)); fmt.Sprint(got) != "[1 2 3 4 5]" {
		t.Fatalf("replayed rows = %v", got)
	}
}

func TestStoreTruncatesTornWALTail(t *testing.T) {
	dir := t.TempDir()
	cfg := testStoreConfig(t)
	cfg.BlockMaxRows = 1000
	cfg.MemTableMaxAge = time.Hour

	st, err := openStore(dir, cfg)
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	appendN(t, st, 3, "x")
	segs, err := listWALSegments(filepath.Join(dir, "wal"))
	if err != nil || len(segs) != 1 {
		t.Fatalf("segments = %v, err = %v", segs, err)
	}
	if err := st.wal.close(); err != nil {
		t.Fatalf("wal close: %v", err)
	}
	path := walSegmentPath(filepath.Join(dir, "wal"), segs[0])
	before, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	// Chop the last record in half.
	if err := os.Truncate(path, before.Size()-5); err != nil {
		t.Fatalf("truncate: %v", err)
	}

	st2, err := openStore(dir, cfg)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st2.Close()
	if got := seqs(st2.LastN(10)); fmt.Sprint(got) != "[1 2]" {
		t.Fatalf("after truncation rows = %v", got)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat after: %v", err)
	}
	if after.Size() >= before.Size() {
		t.Fatalf("torn tail was not truncated: %d -> %d", before.Size(), after.Size())
	}
}

func TestStoreRangeDeleteHidesRows(t *testing.T) {
	dir := t.TempDir()
	cfg := testStoreConfig(t)
	st, err := openStore(dir, cfg)
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	base := appendN(t, st, 8, "d")

	// Delete the 3rd to 5th message (seq 3..5).
	if err := st.DeleteRange(base.Add(2*time.Second).UnixNano(), base.Add(4*time.Second).UnixNano()); err != nil {
		t.Fatalf("DeleteRange: %v", err)
	}
	got := seqs(st.LastN(20))
	if fmt.Sprint(got) != "[1 2 6 7 8]" {
		t.Fatalf("rows after delete = %v", got)
	}
	// Compaction drops blocks that are fully covered and keeps the rest.
	st.compactLocked(time.Now())
	if got := seqs(st.LastN(20)); fmt.Sprint(got) != "[1 2 6 7 8]" {
		t.Fatalf("rows after compact = %v", got)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestStoreRetentionDropsOldest(t *testing.T) {
	dir := t.TempDir()
	cfg := testStoreConfig(t)
	cfg.BlockMaxRows = 2
	cfg.DataMaxBytes = 1 // force retention to drop everything but the newest file
	st, err := openStore(dir, cfg)
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	defer st.Close()
	appendN(t, st, 10, "k")

	stats := st.Stats(1)
	if stats.Files > 2 {
		t.Fatalf("retention kept %d files", stats.Files)
	}
	last := st.LastN(1)
	if len(last) != 1 || last[0].Seq != 10 {
		t.Fatalf("newest row = %v", seqs(last))
	}
	if got := st.LastN(10); len(got) >= 10 {
		t.Fatalf("retention did not drop any file: %d rows", len(got))
	}
}

func TestStoreResetRemovesEverything(t *testing.T) {
	dir := t.TempDir()
	cfg := testStoreConfig(t)
	st, err := openStore(dir, cfg)
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	appendN(t, st, 6, "z")
	if err := st.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if got := st.LastN(10); len(got) != 0 {
		t.Fatalf("rows after reset = %v", seqs(got))
	}
	if _, err := st.Append("after/reset", []byte("x"), 0, false, false, time.Now(), false); err != nil {
		t.Fatalf("append after reset: %v", err)
	}
	if got := seqs(st.LastN(10)); fmt.Sprint(got) != "[1]" {
		t.Fatalf("seq after reset = %v", got)
	}
}

func TestSMAIndexAggregates(t *testing.T) {
	dir := t.TempDir()
	cfg := testStoreConfig(t)
	cfg.BlockMaxRows = 2
	st, err := openStore(dir, cfg)
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	appendN(t, st, 4, "topic")
	stats := st.Stats(2)
	if stats.Total.Count != 4 {
		t.Fatalf("sma total = %+v", stats.Total)
	}
	// appendN gives every message its own topic, so each topic has one message.
	if len(stats.Topics) != 2 || stats.Topics[0].Count != 1 {
		t.Fatalf("top topics = %+v", stats.Topics)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	st2, err := openStore(dir, cfg)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st2.Close()
	stats2 := st2.Stats(2)
	if stats2.Total.Count != 4 || len(stats2.Topics) == 0 {
		t.Fatalf("sma after reload = %+v", stats2)
	}
}

func TestWALReplaySkipsCheckpointedRecords(t *testing.T) {
	dir := t.TempDir()
	cfg := testStoreConfig(t)
	cfg.BlockMaxRows = 2
	st, err := openStore(dir, cfg)
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	appendN(t, st, 4, "c") // two blocks flushed, checkpoint at seq 4
	if err := st.wal.sync(); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if err := st.wal.close(); err != nil {
		t.Fatalf("close wal: %v", err)
	}

	cp, err := readCheckpoint(filepath.Join(dir, "meta", "checkpoint.json"))
	if err != nil {
		t.Fatalf("checkpoint: %v", err)
	}
	if cp.Seq != 4 {
		t.Fatalf("checkpoint seq = %d", cp.Seq)
	}

	st2, err := openStore(dir, cfg)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st2.Close()
	if got := seqs(st2.LastN(10)); fmt.Sprint(got) != "[1 2 3 4]" {
		t.Fatalf("rows after replay = %v", got)
	}
	if got := len(st2.memSnapshot()); got != 0 {
		t.Fatalf("replay duplicated %d rows", got)
	}
}

func TestExportNDJSONHasOneRowPerLine(t *testing.T) {
	dir := t.TempDir()
	cfg := testStoreConfig(t)
	st, err := openStore(dir, cfg)
	if err != nil {
		t.Fatalf("openStore: %v", err)
	}
	defer st.Close()
	appendN(t, st, 5, "e")

	var buf bytes.Buffer
	if _, err := st.Export(&buf, 0, 0); err != nil {
		t.Fatalf("export: %v", err)
	}
	sc := bufio.NewScanner(&buf)
	n := 0
	for sc.Scan() {
		var dto messageDTO
		if err := json.Unmarshal(sc.Bytes(), &dto); err != nil {
			t.Fatalf("line %d: %v", n, err)
		}
		n++
	}
	if n != 5 {
		t.Fatalf("exported %d lines", n)
	}
}
