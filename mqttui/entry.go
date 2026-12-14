package mqttui

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"time"
)

// Entry is one stored message. Seq is assigned by the store and is strictly
// increasing per connection, which gives the frontend a stable cursor.
type Entry struct {
	Seq       uint64 `json:"seq"`
	Ts        int64  `json:"ts"` // UnixNano
	Topic     string `json:"topic"`
	Payload   []byte `json:"-"`
	QoS       byte   `json:"qos"`
	Retain    bool   `json:"retain,omitempty"`
	Dup       bool   `json:"dup,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Out       bool   `json:"out,omitempty"`
}

// Time returns the entry timestamp as a time.Time.
func (e Entry) Time() time.Time { return time.Unix(0, e.Ts) }

const (
	walRecordHeader = 32

	flagRetain    uint8 = 1 << 0
	flagDup       uint8 = 1 << 1
	flagTruncated uint8 = 1 << 2
	flagOutbound  uint8 = 1 << 3
)

var crcTable = crc32.MakeTable(crc32.Castagnoli)

var errBadRecord = errors.New("mqttui: malformed record")

// encodeWALRecord appends one length-prefixed, CRC protected record to dst.
//
//	len(4) crc(4) seq(8) ts(8) flags(1) qos(1) topicLen(2) payloadLen(4) topic payload
func encodeWALRecord(dst []byte, e Entry) []byte {
	payloadLen := len(e.Payload)
	topicLen := len(e.Topic)
	if topicLen > 0xFFFF {
		topicLen = 0xFFFF
		e.Topic = e.Topic[:0xFFFF]
	}
	total := walRecordHeader + topicLen + payloadLen
	start := len(dst)
	dst = append(dst, make([]byte, total)...)
	rec := dst[start:]

	binary.LittleEndian.PutUint32(rec[0:4], uint32(total))
	// crc is written last, over rec[8:]
	binary.LittleEndian.PutUint64(rec[8:16], e.Seq)
	binary.LittleEndian.PutUint64(rec[16:24], uint64(e.Ts))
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
	rec[24] = flags
	rec[25] = e.QoS
	binary.LittleEndian.PutUint16(rec[26:28], uint16(topicLen))
	binary.LittleEndian.PutUint32(rec[28:32], uint32(payloadLen))
	copy(rec[32:32+topicLen], e.Topic)
	copy(rec[32+topicLen:], e.Payload)
	binary.LittleEndian.PutUint32(rec[4:8], crc32.Checksum(rec[8:], crcTable))
	return dst
}

// decodeWALRecord parses one record from the head of b and returns the entry
// and the total record length. A CRC mismatch or a bogus length yields
// errBadRecord so replay can truncate the tail.
func decodeWALRecord(b []byte) (Entry, int, error) {
	if len(b) < walRecordHeader {
		return Entry{}, 0, errBadRecord
	}
	total := int(binary.LittleEndian.Uint32(b[0:4]))
	if total < walRecordHeader || total > len(b) {
		return Entry{}, 0, errBadRecord
	}
	want := binary.LittleEndian.Uint32(b[4:8])
	if crc32.Checksum(b[8:total], crcTable) != want {
		return Entry{}, 0, errBadRecord
	}
	e := Entry{
		Seq:   binary.LittleEndian.Uint64(b[8:16]),
		Ts:    int64(binary.LittleEndian.Uint64(b[16:24])),
		QoS:   b[25],
		Topic: string(b[32 : 32+int(binary.LittleEndian.Uint16(b[26:28]))]),
	}
	flags := b[24]
	e.Retain = flags&flagRetain != 0
	e.Dup = flags&flagDup != 0
	e.Truncated = flags&flagTruncated != 0
	e.Out = flags&flagOutbound != 0
	topicLen := int(binary.LittleEndian.Uint16(b[26:28]))
	payloadLen := int(binary.LittleEndian.Uint32(b[28:32]))
	start := 32 + topicLen
	if start+payloadLen > total {
		return Entry{}, 0, fmt.Errorf("%w: payload overruns record", errBadRecord)
	}
	if payloadLen > 0 {
		e.Payload = make([]byte, payloadLen)
		copy(e.Payload, b[start:start+payloadLen])
	}
	return e, total, nil
}

// walSyncMode mirrors TDengine's wal_level trade-off: no fsync, periodic group
// commit, or fsync after every batch. It is not a copy of TDengine's numbering.
type walSyncMode int

const (
	walSyncInterval walSyncMode = iota // default: group commit every WALSyncInterval
	walSyncNone                        // rely on the OS page cache
	walSyncAlways                      // fsync after every appended batch
)

func (m walSyncMode) String() string {
	switch m {
	case walSyncNone:
		return "none"
	case walSyncAlways:
		return "always"
	default:
		return "interval"
	}
}
