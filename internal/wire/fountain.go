package wire

import (
	"crypto/subtle"
	"encoding/binary"
)

// Fountain coding: after the first pass the sender emits endless repair frames,
// each the XOR of a pseudo-random half of one block's chunks. The receiver can
// rebuild a block from any chunks and repair frames that together span it
// (about two more than it is short of), so it never waits for a particular
// lost frame.
//
//	repair : 'F' streamID(4) id(4) totalChunks(4) mix[chunkSize]

const kindRepair = 'F'

// BlockMax bounds a block, which bounds the receiver's solving cost.
const BlockMax = 256

// Repair is one mixed frame. Which chunks went into it follows from
// (StreamID, ID, TotalChunks); see Mix.
type Repair struct {
	StreamID    uint32
	ID          uint32
	TotalChunks int
	Data        []byte
}

// Blocks is how many blocks total chunks are split into. Chunk seq belongs to
// block seq % Blocks, spreading a burst of losses across them.
func Blocks(total int) int { return max(1, (total+BlockMax-1)/BlockMax) }

// Mix returns the block repair frame id covers and the seqs XORed into it.
func Mix(streamID, id uint32, total int) (block int, seqs []int) {
	n := Blocks(total)
	block = int(id % uint32(n))
	x := uint64(streamID)<<32 | uint64(id)
	var bits uint64
	for i, seq := 0, block; seq < total; i, seq = i+1, seq+n {
		if i%64 == 0 { // splitmix64
			x += 0x9e3779b97f4a7c15
			bits = (x ^ x>>30) * 0xbf58476d1ce4e5b9
			bits = (bits ^ bits>>27) * 0x94d049bb133111eb
			bits ^= bits >> 31
		}
		if bits>>(i%64)&1 != 0 {
			seqs = append(seqs, seq)
		}
	}
	if len(seqs) == 0 && block < total { // never send an empty mix
		members := (total - block + n - 1) / n
		seqs = []int{block + int(id%uint32(members))*n}
	}
	return block, seqs
}

// Repair renders repair frame id as QR text, the same length as a data frame.
func (s Stream) Repair(id uint32) string {
	buf := make([]byte, s.frameLen())
	buf[0] = kindRepair
	binary.BigEndian.PutUint32(buf[1:], s.ID)
	binary.BigEndian.PutUint32(buf[5:], id)
	binary.BigEndian.PutUint32(buf[9:], uint32(s.NumChunks()))
	mix := buf[dataHdr:]
	_, seqs := Mix(s.ID, id, s.NumChunks())
	for _, seq := range seqs {
		start := seq * s.chunkSize
		if start < len(s.comp) {
			// XORBytes stops at the shorter input; the zero padding is a no-op
			subtle.XORBytes(mix, mix, s.comp[start:min(start+s.chunkSize, len(s.comp))])
		}
	}
	return string(buf)
}
