package main

// protobuf wire codec（手写，与面板 AgenProto.cc 的 pb::Writer/Reader 同构）
// 覆盖 varint/fixed64/len-delim——agen.proto 一期消息集够用。

import (
	"encoding/binary"
	"math"
)

type pbw struct{ b []byte }

func (w *pbw) tag(field, wire int) {
	w.varintRaw(uint64(field)<<3 | uint64(wire))
}

func (w *pbw) varintRaw(v uint64) {
	var tmp [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(tmp[:], v)
	w.b = append(w.b, tmp[:n]...)
}

func (w *pbw) varint(field int, v uint64) {
	w.tag(field, 0)
	w.varintRaw(v)
}

func (w *pbw) boolean(field int, v bool) {
	w.tag(field, 0)
	if v {
		w.varintRaw(1)
	} else {
		w.varintRaw(0)
	}
}

func (w *pbw) fixed64(field int, v uint64) {
	w.tag(field, 1)
	var tmp [8]byte
	binary.LittleEndian.PutUint64(tmp[:], v)
	w.b = append(w.b, tmp[:]...)
}

func (w *pbw) dbl(field int, v float64) {
	w.fixed64(field, math.Float64bits(v))
}

func (w *pbw) str(field int, s string) {
	w.tag(field, 2)
	w.varintRaw(uint64(len(s)))
	w.b = append(w.b, s...)
}

func (w *pbw) sub(field int, sub []byte) {
	w.str(field, string(sub))
}

type pbr struct {
	d   []byte
	pos int
}

func (r *pbr) next() (field int, wire int) {
	if r.pos >= len(r.d) {
		return 0, 0
	}
	t, n := binary.Uvarint(r.d[r.pos:])
	if n <= 0 {
		r.pos = len(r.d)
		return 0, 0
	}
	r.pos += n
	return int(t >> 3), int(t & 7)
}

func (r *pbr) varint() uint64 {
	v, n := binary.Uvarint(r.d[r.pos:])
	if n <= 0 {
		r.pos = len(r.d)
		return 0
	}
	r.pos += n
	return v
}

func (r *pbr) dbl() float64 {
	if r.pos+8 > len(r.d) {
		r.pos = len(r.d)
		return 0
	}
	u := binary.LittleEndian.Uint64(r.d[r.pos:])
	r.pos += 8
	return math.Float64frombits(u)
}

func (r *pbr) str() string {
	n := int(r.varint())
	if r.pos+n > len(r.d) {
		r.pos = len(r.d)
		return ""
	}
	s := string(r.d[r.pos : r.pos+n])
	r.pos += n
	return s
}

func (r *pbr) skip(wire int) {
	switch wire {
	case 0:
		r.varint()
	case 1:
		r.pos += 8
	case 2:
		r.pos += int(r.varint())
	case 5:
		r.pos += 4
	default:
		r.pos = len(r.d)
	}
	if r.pos > len(r.d) {
		r.pos = len(r.d)
	}
}
