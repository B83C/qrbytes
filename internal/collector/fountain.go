package collector

import (
	"crypto/subtle"
	"math/bits"

	"qr-clip/internal/wire"
)

// solver does incremental Gaussian elimination over GF(2) for one block. A
// column is a chunk's position in the block; chunks received directly go in as
// single-bit rows.
type solver struct {
	rows  []*equation // rows[p] has p as its lowest set column
	rank  int
	known int // members held in Collector.chunks
}

type equation struct {
	cols [wire.BlockMax / 64]uint64
	data []byte
}

func (e *equation) set(i int)      { e.cols[i/64] |= 1 << (i % 64) }
func (e *equation) has(i int) bool { return e.cols[i/64]&(1<<(i%64)) != 0 }

func (e *equation) lowest() int {
	for w, v := range e.cols {
		if v != 0 {
			return w*64 + bits.TrailingZeros64(v)
		}
	}
	return -1
}

func (e *equation) xor(o *equation) {
	for i := range e.cols {
		e.cols[i] ^= o.cols[i]
	}
	subtle.XORBytes(e.data, e.data, o.data)
}

// insert adds e (which it consumes) and reports whether it told us anything new.
func (s *solver) insert(e *equation) bool {
	for p := e.lowest(); p >= 0; p = e.lowest() {
		if s.rows[p] == nil {
			s.rows[p] = e
			s.rank++
			return true
		}
		e.xor(s.rows[p])
	}
	return false
}

func (c *Collector) unit(pos int, chunk []byte) *equation {
	e := &equation{data: make([]byte, c.chunkSize)}
	e.set(pos)
	copy(e.data, chunk)
	return e
}

// offerRepair feeds in a mixed frame; true if it got us closer to complete.
func (c *Collector) offerRepair(r *wire.Repair) bool {
	if !c.locked {
		c.lock(r.StreamID, r.TotalChunks)
	}
	if r.StreamID != c.StreamID || r.TotalChunks != c.Total || c.Total <= 0 || len(r.Data) == 0 {
		return false
	}
	if c.chunkSize == 0 {
		c.chunkSize = len(r.Data)
	}
	if len(r.Data) != c.chunkSize {
		return false
	}
	blocks := wire.Blocks(c.Total)
	block, seqs := wire.Mix(r.StreamID, r.ID, c.Total)
	if block >= c.Total {
		return false
	}
	s := c.solvers[block]
	if s == nil {
		members := (c.Total - block + blocks - 1) / blocks
		s = &solver{rows: make([]*equation, members)}
		for pos := range members {
			if chunk, ok := c.chunks[block+pos*blocks]; ok {
				s.insert(c.unit(pos, chunk))
				s.known++
			}
		}
		if s.known == members {
			return false // nothing missing here
		}
		c.solvers[block] = s
	}
	e := &equation{data: append([]byte(nil), r.Data...)}
	for _, seq := range seqs {
		e.set((seq - block) / blocks)
	}
	added := s.insert(e)
	c.solve(block)
	return added
}

// learned tells a block's solver about a chunk received directly.
func (c *Collector) learned(seq int) {
	blocks := wire.Blocks(c.Total)
	block := seq % blocks
	if s := c.solvers[block]; s != nil {
		s.insert(c.unit(seq/blocks, c.chunks[seq]))
		s.known++
		c.solve(block)
	}
}

// solve recovers a block's chunks once its equations span it.
func (c *Collector) solve(block int) {
	s := c.solvers[block]
	if s == nil || s.rank < len(s.rows) {
		return
	}
	// back-substitute from the last column, leaving each row a single chunk
	for p := len(s.rows) - 1; p >= 0; p-- {
		for q := p + 1; q < len(s.rows); q++ {
			if s.rows[p].has(q) {
				s.rows[p].xor(s.rows[q])
			}
		}
	}
	blocks := wire.Blocks(c.Total)
	for p, e := range s.rows {
		if seq := block + p*blocks; c.chunks[seq] == nil {
			c.chunks[seq] = e.data
		}
	}
	delete(c.solvers, block)
}
