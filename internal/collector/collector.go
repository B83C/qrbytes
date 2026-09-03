// Package collector accumulates QR frames from one stream and reassembles them.
package collector

import (
	"fmt"

	"qr-clip/internal/payload"
	"qr-clip/internal/wire"
)

// Collector locks onto the first stream it sees and ignores the rest.
type Collector struct {
	StreamID uint32
	Total    int
	OrigLen  int
	CompLen  int
	Mode     int // wire.ModeText | wire.ModeArchive (from the header)

	// SenderCycle is the highest loop counter the sender has reported in a
	// header frame — the reliable "the sender has looped N times" signal
	// (seq-order is meaningless once several chunks share one screenshot).
	SenderCycle int

	locked     bool
	haveHeader bool
	chunks     map[int][]byte
}

// New returns an empty Collector.
func New() *Collector {
	return &Collector{chunks: map[int][]byte{}}
}

// Locked reports whether a stream has been latched.
func (c *Collector) Locked() bool { return c.locked }

// Count is the number of distinct chunks stored.
func (c *Collector) Count() int { return len(c.chunks) }

// Has reports whether chunk seq has been received.
func (c *Collector) Has(seq int) bool { _, ok := c.chunks[seq]; return ok }

// Offer feeds one decoded frame in. It returns true if this frame added a chunk
// not seen before.
func (c *Collector) Offer(f wire.Frame) bool {
	switch {
	case f.H != nil:
		h := f.H
		if !c.locked {
			c.lock(h.StreamID, h.TotalChunks)
		}
		if h.StreamID != c.StreamID {
			return false
		}
		if h.Cycle > c.SenderCycle {
			c.SenderCycle = h.Cycle
		}
		if !c.haveHeader {
			c.haveHeader = true
			c.OrigLen = h.OrigLen
			c.CompLen = h.CompLen
			c.Mode = h.Mode
		}
		return false

	case f.D != nil:
		d := f.D
		if !c.locked {
			c.lock(d.StreamID, d.TotalChunks)
		}
		if d.StreamID != c.StreamID {
			return false // a different stream — ignore
		}
		if d.Seq < 0 || d.Seq >= c.Total {
			return false
		}
		if _, ok := c.chunks[d.Seq]; ok {
			return false
		}
		buf := make([]byte, len(d.Chunk))
		copy(buf, d.Chunk)
		c.chunks[d.Seq] = buf
		return true
	}
	return false
}

func (c *Collector) lock(id uint32, total int) {
	c.locked = true
	c.StreamID = id
	c.Total = total
}

// HaveHeader reports whether the stream header has been decoded.
func (c *Collector) HaveHeader() bool { return c.haveHeader }

// Complete reports whether the header plus every chunk have arrived.
func (c *Collector) Complete() bool {
	return c.locked && c.haveHeader && len(c.chunks) == c.Total
}

// Missing lists absent chunk indices.
func (c *Collector) Missing() []int {
	_, miss := wire.Reassemble(c.chunks, c.Total)
	return miss
}

// Payload reassembles and decompresses the stream. It errors unless Complete.
func (c *Collector) Payload() ([]byte, error) {
	if !c.haveHeader {
		return nil, fmt.Errorf("no header yet")
	}
	comp, miss := wire.Reassemble(c.chunks, c.Total)
	if len(miss) != 0 {
		return nil, fmt.Errorf("incomplete: missing %v", miss)
	}
	if c.CompLen > 0 && c.CompLen <= len(comp) {
		comp = comp[:c.CompLen] // drop zero-padding from the last chunk
	}
	if got := wire.StreamID(comp); got != c.StreamID {
		return nil, fmt.Errorf("checksum mismatch (have %08x want %08x)", got, c.StreamID)
	}
	return payload.Decompress(comp)
}
