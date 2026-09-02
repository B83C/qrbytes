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
	Cycles   int // completed sender cycles observed (via seq wrap)

	locked  bool
	chunks  map[int][]byte
	lastSeq int
}

// New returns an empty Collector.
func New() *Collector {
	return &Collector{chunks: map[int][]byte{}, lastSeq: -1}
}

// Locked reports whether a stream has been latched.
func (c *Collector) Locked() bool { return c.locked }

// Count is the number of distinct chunks stored.
func (c *Collector) Count() int { return len(c.chunks) }

// Offer feeds one decoded frame in. It returns true if this frame added a chunk
// not seen before.
func (c *Collector) Offer(f wire.Frame) bool {
	switch {
	case f.H != nil:
		h := f.H
		if !c.locked {
			c.lock(h.StreamID, h.TotalChunks, h.OrigLen)
		}
		return false

	case f.D != nil:
		d := f.D
		if !c.locked {
			c.lock(d.StreamID, d.TotalChunks, 0)
		}
		if d.StreamID != c.StreamID {
			return false // a different stream — ignore
		}
		if d.Seq < c.lastSeq {
			c.Cycles++
		}
		c.lastSeq = d.Seq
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

func (c *Collector) lock(id uint32, total, origLen int) {
	c.locked = true
	c.StreamID = id
	c.Total = total
	if origLen > 0 {
		c.OrigLen = origLen
	}
}

// Complete reports whether every chunk has arrived.
func (c *Collector) Complete() bool { return c.locked && len(c.chunks) == c.Total }

// Missing lists absent chunk indices.
func (c *Collector) Missing() []int {
	_, miss := wire.Reassemble(c.chunks, c.Total)
	return miss
}

// Payload reassembles and decompresses the stream. It errors unless Complete.
func (c *Collector) Payload() ([]byte, error) {
	comp, miss := wire.Reassemble(c.chunks, c.Total)
	if len(miss) != 0 {
		return nil, fmt.Errorf("incomplete: missing %v", miss)
	}
	if got := wire.StreamID(comp); got != c.StreamID {
		return nil, fmt.Errorf("checksum mismatch (have %08x want %08x)", got, c.StreamID)
	}
	return payload.Decompress(comp)
}
