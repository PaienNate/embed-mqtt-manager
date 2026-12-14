package mqttui

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"math"
	"os"
	"sort"
)

const (
	blockMagic      = 0x4D51 // "QM"
	blockVersion    = 1
	blockHeaderSize = 64
	headRecordSize  = 56

	dataFilePat = "data-%06d.col"
	headFilePat = "head-%06d.idx"
	smaFilePat  = "sma-%06d.jsonl"
	tombFilePat = "tomb-%06d.jsonl"
)

// maxBlockRows guards against a corrupted header asking for a huge allocation.
const maxBlockRows = 1 << 20

var errBadBlock = errors.New("mqttui: malformed block file")

// blockMeta is what the BRIN-style head index stores for one block: the time
// and sequence ranges plus where the block lives in the data file.
type blockMeta struct {
	MinTs  int64
	MaxTs  int64
	MinSeq uint64
	MaxSeq uint64
	Off    int64
	Size   int64
	Rows   uint32
}

func (m blockMeta) overlaps(fromTs, toTs int64) bool {
	if fromTs > 0 && m.MaxTs < fromTs {
		return false
	}
	if toTs > 0 && m.MinTs > toTs {
		return false
	}
	return true
}

func (m blockMeta) containsSeq(seq uint64) bool {
	return seq >= m.MinSeq && seq <= m.MaxSeq
}

// encodeBlock lays out one immutable block in the columnar format described in
// the design plan. Rows are ordered by seq ascending; ts is expected to be
// roughly ascending too (MQTT arrival order).
func encodeBlock(entries []Entry) ([]byte, blockMeta, error) {
	if len(entries) == 0 {
		return nil, blockMeta{}, errors.New("mqttui: cannot encode an empty block")
	}
	rows := len(entries)

	topics := make([]string, 0, 8)
	topicID := make(map[string]uint16, 8)
	ids := make([]uint16, rows)
	for i, e := range entries {
		id, ok := topicID[e.Topic]
		if !ok {
			if len(topics) >= math.MaxUint16 {
				return nil, blockMeta{}, errors.New("mqttui: too many distinct topics in one block")
			}
			id = uint16(len(topics))
			topicID[e.Topic] = id
			topics = append(topics, e.Topic)
		}
		ids[i] = id
	}

	topicTableLen := 2
	for _, t := range topics {
		topicTableLen += 4 + len(t)
	}
	payloadLen := 0
	for _, e := range entries {
		payloadLen += len(e.Payload)
	}
	colsLen := rows * (8 + 8 + 1 + 1 + 2 + 4 + 4)
	bodyLen := colsLen + topicTableLen + payloadLen

	body := make([]byte, bodyLen)
	seqCol := body[0 : rows*8]
	tsCol := body[rows*8 : rows*16]
	flagsCol := body[rows*16 : rows*17]
	qosCol := body[rows*17 : rows*18]
	topicCol := body[rows*18 : rows*20]
	plenCol := body[rows*20 : rows*24]
	poffCol := body[rows*24 : rows*28]
	topicTable := body[colsLen : colsLen+topicTableLen]
	payloadArea := body[colsLen+topicTableLen:]

	meta := blockMeta{Rows: uint32(rows), MinSeq: entries[0].Seq, MaxSeq: entries[0].Seq, MinTs: entries[0].Ts, MaxTs: entries[0].Ts}
	payloadOff := 0
	for i, e := range entries {
		binary.LittleEndian.PutUint64(seqCol[i*8:], e.Seq)
		binary.LittleEndian.PutUint64(tsCol[i*8:], uint64(e.Ts))
		var flags uint8
		if e.Retain {
			flags |= flagRetain
		}
		if e.Dup {
			flags |= flagDup
		}
		if e.Truncated {
			flags |= flagTruncated
		}
		if e.Out {
			flags |= flagOutbound
		}
		flagsCol[i] = flags
		qosCol[i] = e.QoS
		binary.LittleEndian.PutUint16(topicCol[i*2:], ids[i])
		binary.LittleEndian.PutUint32(plenCol[i*4:], uint32(len(e.Payload)))
		binary.LittleEndian.PutUint32(poffCol[i*4:], uint32(payloadOff))
		copy(payloadArea[payloadOff:], e.Payload)
		payloadOff += len(e.Payload)

		if e.Seq < meta.MinSeq {
			meta.MinSeq = e.Seq
		}
		if e.Seq > meta.MaxSeq {
			meta.MaxSeq = e.Seq
		}
		if e.Ts < meta.MinTs {
			meta.MinTs = e.Ts
		}
		if e.Ts > meta.MaxTs {
			meta.MaxTs = e.Ts
		}
	}

	binary.LittleEndian.PutUint16(topicTable[0:2], uint16(len(topics)))
	off := 2
	for id, t := range topics {
		binary.LittleEndian.PutUint16(topicTable[off:], uint16(id))
		binary.LittleEndian.PutUint16(topicTable[off+2:], uint16(len(t)))
		copy(topicTable[off+4:], t)
		off += 4 + len(t)
	}

	out := make([]byte, blockHeaderSize+bodyLen)
	binary.LittleEndian.PutUint16(out[0:2], blockMagic)
	out[2] = blockVersion
	binary.LittleEndian.PutUint32(out[4:8], uint32(rows))
	binary.LittleEndian.PutUint64(out[8:16], uint64(meta.MinTs))
	binary.LittleEndian.PutUint64(out[16:24], uint64(meta.MaxTs))
	binary.LittleEndian.PutUint64(out[24:32], meta.MinSeq)
	binary.LittleEndian.PutUint64(out[32:40], meta.MaxSeq)
	binary.LittleEndian.PutUint32(out[40:44], uint32(colsLen))
	binary.LittleEndian.PutUint32(out[44:48], uint32(colsLen+topicTableLen))
	binary.LittleEndian.PutUint32(out[48:52], uint32(payloadLen))
	copy(out[blockHeaderSize:], body)
	binary.LittleEndian.PutUint32(out[52:56], crc32.Checksum(body, crcTable))
	return out, meta, nil
}

// decodeBlock parses one block. off is the block's offset in the data file and
// is filled into the returned meta so callers can deduplicate against the head
// index.
func decodeBlock(data []byte, off int64) ([]Entry, blockMeta, error) {
	if len(data) < blockHeaderSize {
		return nil, blockMeta{}, errBadBlock
	}
	if binary.LittleEndian.Uint16(data[0:2]) != blockMagic {
		return nil, blockMeta{}, fmt.Errorf("%w: bad magic", errBadBlock)
	}
	if data[2] != blockVersion {
		return nil, blockMeta{}, fmt.Errorf("%w: unsupported version %d", errBadBlock, data[2])
	}
	rows := binary.LittleEndian.Uint32(data[4:8])
	if rows == 0 || rows > maxBlockRows {
		return nil, blockMeta{}, fmt.Errorf("%w: implausible row count %d", errBadBlock, rows)
	}
	meta := blockMeta{
		MinTs:  int64(binary.LittleEndian.Uint64(data[8:16])),
		MaxTs:  int64(binary.LittleEndian.Uint64(data[16:24])),
		MinSeq: binary.LittleEndian.Uint64(data[24:32]),
		MaxSeq: binary.LittleEndian.Uint64(data[32:40]),
		Rows:   rows,
		Off:    off,
		Size:   int64(len(data)),
	}
	body := data[blockHeaderSize:]
	if crc32.Checksum(body, crcTable) != binary.LittleEndian.Uint32(data[52:56]) {
		return nil, meta, fmt.Errorf("%w: crc mismatch", errBadBlock)
	}
	colsLen := int(binary.LittleEndian.Uint32(data[40:44]))
	topicTableOff := int(binary.LittleEndian.Uint32(data[44:48]))
	payloadLen := int(binary.LittleEndian.Uint32(data[48:52]))
	if colsLen < 0 || topicTableOff < colsLen || payloadLen < 0 ||
		topicTableOff+payloadLen > len(body) {
		return nil, meta, fmt.Errorf("%w: section offsets out of range", errBadBlock)
	}
	if colsLen != int(rows)*28 {
		return nil, meta, fmt.Errorf("%w: column section size mismatch", errBadBlock)
	}

	seqCol := body[0 : rows*8]
	tsCol := body[rows*8 : rows*16]
	flagsCol := body[rows*16 : rows*17]
	qosCol := body[rows*17 : rows*18]
	topicCol := body[rows*18 : rows*20]
	plenCol := body[rows*20 : rows*24]
	poffCol := body[rows*24 : rows*28]
	topicTable := body[colsLen:topicTableOff]
	payloadArea := body[topicTableOff : topicTableOff+payloadLen]

	topicNames := make(map[uint16]string, 8)
	if len(topicTable) < 2 {
		return nil, meta, fmt.Errorf("%w: truncated topic table", errBadBlock)
	}
	count := int(binary.LittleEndian.Uint16(topicTable[0:2]))
	p := 2
	for i := 0; i < count; i++ {
		if p+4 > len(topicTable) {
			return nil, meta, fmt.Errorf("%w: truncated topic entry", errBadBlock)
		}
		id := binary.LittleEndian.Uint16(topicTable[p:])
		l := int(binary.LittleEndian.Uint16(topicTable[p+2:]))
		p += 4
		if p+l > len(topicTable) {
			return nil, meta, fmt.Errorf("%w: topic overruns table", errBadBlock)
		}
		topicNames[id] = string(topicTable[p : p+l])
		p += l
	}

	out := make([]Entry, rows)
	for i := 0; i < int(rows); i++ {
		e := Entry{
			Seq: binary.LittleEndian.Uint64(seqCol[i*8:]),
			Ts:  int64(binary.LittleEndian.Uint64(tsCol[i*8:])),
			QoS: qosCol[i],
		}
		flags := flagsCol[i]
		e.Retain = flags&flagRetain != 0
		e.Dup = flags&flagDup != 0
		e.Truncated = flags&flagTruncated != 0
		e.Out = flags&flagOutbound != 0
		e.Topic = topicNames[binary.LittleEndian.Uint16(topicCol[i*2:])]
		plen := int(binary.LittleEndian.Uint32(plenCol[i*4:]))
		poff := int(binary.LittleEndian.Uint32(poffCol[i*4:]))
		if poff < 0 || plen < 0 || poff+plen > len(payloadArea) {
			return nil, meta, fmt.Errorf("%w: payload overruns area", errBadBlock)
		}
		if plen > 0 {
			e.Payload = make([]byte, plen)
			copy(e.Payload, payloadArea[poff:poff+plen])
		}
		out[i] = e
	}
	return out, meta, nil
}

// readHead loads a head file (the BRIN index of one data file).
func readHead(path string) ([]blockMeta, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	n := len(data) / headRecordSize
	out := make([]blockMeta, 0, n)
	for i := 0; i < n; i++ {
		rec := data[i*headRecordSize : (i+1)*headRecordSize]
		out = append(out, blockMeta{
			MinTs:  int64(binary.LittleEndian.Uint64(rec[0:8])),
			MaxTs:  int64(binary.LittleEndian.Uint64(rec[8:16])),
			MinSeq: binary.LittleEndian.Uint64(rec[16:24]),
			MaxSeq: binary.LittleEndian.Uint64(rec[24:32]),
			Off:    int64(binary.LittleEndian.Uint64(rec[32:40])),
			Size:   int64(binary.LittleEndian.Uint64(rec[40:48])),
			Rows:   binary.LittleEndian.Uint32(rec[48:52]),
		})
	}
	return out, nil
}

// writeHead writes a head file atomically (tmp + rename), so readers never see
// a half written index.
func writeHead(path string, metas []blockMeta) error {
	buf := make([]byte, len(metas)*headRecordSize)
	for i, m := range metas {
		rec := buf[i*headRecordSize : (i+1)*headRecordSize]
		binary.LittleEndian.PutUint64(rec[0:8], uint64(m.MinTs))
		binary.LittleEndian.PutUint64(rec[8:16], uint64(m.MaxTs))
		binary.LittleEndian.PutUint64(rec[16:24], m.MinSeq)
		binary.LittleEndian.PutUint64(rec[24:32], m.MaxSeq)
		binary.LittleEndian.PutUint64(rec[32:40], uint64(m.Off))
		binary.LittleEndian.PutUint64(rec[40:48], uint64(m.Size))
		binary.LittleEndian.PutUint32(rec[48:52], m.Rows)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// searchHeadTS returns the index of the first block whose MaxTs >= ts.
func searchHeadTS(metas []blockMeta, ts int64) int {
	return sort.Search(len(metas), func(i int) bool { return metas[i].MaxTs >= ts })
}

// searchHeadSeq returns the index of the first block whose MaxSeq >= seq.
func searchHeadSeq(metas []blockMeta, seq uint64) int {
	return sort.Search(len(metas), func(i int) bool { return metas[i].MaxSeq >= seq })
}
