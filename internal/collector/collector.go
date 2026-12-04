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

	// CyclesSeen is how many times the sender has looped SINCE this collector
	// first saw a header — the sender runs forever, so its absolute counter is
	// meaningless. (seq-order can't tell you either once a screenshot holds a
	// whole grid.)
	CyclesSeen int

	baseCycle int
	sawCycle  bool

	locked     bool
	haveHeader bool
	chunkSize  int // bytes per data frame, learned from the first data frame
	chunks     map[int][]byte
	whole      []byte          // set when a single-frame 'W' payload arrives
	solvers    map[int]*solver // per block, once repair frames arrive for it

	onLock func(streamID uint32) // called once, when a stream is first latched
}

// OnLock registers a callback fired the first time a stream is latched (from a
// header or data frame) — the point at which the streamID is known and saved
// state for it can be merged in.
func (c *Collector) OnLock(fn func(streamID uint32)) { c.onLock = fn }

// New returns an empty Collector.
func New() *Collector {
	return &Collector{chunks: map[int][]byte{}, solvers: map[int]*solver{}}
}

// Locked reports whether a stream has been latched.
func (c *Collector) Locked() bool { return c.locked }

// Count is the number of chunks' worth of data held: those stored, plus those
// repair frames have pinned down but not yet solved.
func (c *Collector) Count() int {
	n := len(c.chunks)
	for _, s := range c.solvers {
		n += s.rank - s.known
	}
	return n
}

// Has reports whether chunk seq has been received.
func (c *Collector) Has(seq int) bool { _, ok := c.chunks[seq]; return ok }

// Offer feeds one decoded frame in. It returns true if this frame added a chunk
// not seen before.
func (c *Collector) Offer(f wire.Frame) bool {
	switch {
	case f.W != nil:
		if c.whole != nil {
			return false
		}
		w := f.W
		c.locked, c.haveHeader = true, true
		c.StreamID = w.StreamID
		c.Total = 1
		c.OrigLen, c.Mode = w.OrigLen, w.Mode
		c.CompLen = len(w.Comp)
		c.whole = append([]byte(nil), w.Comp...)
		return true

	case f.H != nil:
		h := f.H
		if !c.locked {
			c.lock(h.StreamID, h.TotalChunks)
		}
		if h.StreamID != c.StreamID {
			return false
		}
		if !c.sawCycle {
			c.sawCycle = true
			c.baseCycle = h.Cycle
		}
		if seen := h.Cycle - c.baseCycle; seen > c.CyclesSeen {
			c.CyclesSeen = seen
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
		if c.chunkSize == 0 {
			c.chunkSize = len(d.Chunk)
		}
		buf := make([]byte, len(d.Chunk))
		copy(buf, d.Chunk)
		c.chunks[d.Seq] = buf
		c.learned(d.Seq)
		return true

	case f.R != nil:
		return c.offerRepair(f.R)
	}
	return false
}

func (c *Collector) lock(id uint32, total int) {
	c.locked = true
	c.StreamID = id
	c.Total = total
	if c.onLock != nil {
		fn := c.onLock
		c.onLock = nil
		fn(id)
	}
}

// HaveHeader reports whether the stream header has been decoded.
func (c *Collector) HaveHeader() bool { return c.haveHeader }

// Complete reports whether the whole payload is available.
func (c *Collector) Complete() bool {
	if c.whole != nil {
		return true
	}
	return c.locked && c.haveHeader && len(c.chunks) == c.Total
}

// Missing lists absent chunk indices.
func (c *Collector) Missing() []int {
	_, miss := wire.Reassemble(c.chunks, c.Total)
	return miss
}

// ChunkSize is the data-frame size the sender used (0 until a data frame lands).
func (c *Collector) ChunkSize() int { return c.chunkSize }

// MissingRanges is Missing() as a compact "3-6,42,55-56" string.
func (c *Collector) MissingRanges() string { return wire.FormatRanges(c.Missing()) }

// Payload reassembles and decompresses the stream. It errors unless Complete.
func (c *Collector) Payload() ([]byte, error) {
	if c.whole != nil {
		return payload.Decompress(c.whole)
	}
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
