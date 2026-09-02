// Package wire defines the QR frame format shared by qr-send and qr-recv.
//
// A payload is zstd-compressed, then split into fixed-size chunks. Two frame
// kinds cross the screen, each rendered as one QR code and base64-encoded so the
// QR carries only ASCII (8-bit-safe across encoders/decoders):
//
//	header : 'H' streamID(4) totalChunks(4) origLen(4)
//	data   : 'D' streamID(4) seq(4) totalChunks(4) chunkBytes...
//
// streamID is crc32(compressed payload); it lets the receiver lock onto one
// send and ignore frames from a different one. The sender emits a header at the
// top of every cycle so a late receiver still learns the geometry.
package wire

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
)

// ChunkSize is the number of compressed bytes carried per data frame. Kept small
// so the resulting QR stays legible in a screenshot of a normal-sized window.
const ChunkSize = 700

const (
	kindHeader = 'H'
	kindData   = 'D'
)

var b64 = base64.StdEncoding

// Header describes a stream.
type Header struct {
	StreamID    uint32
	TotalChunks int
	OrigLen     int
}

// Data is one chunk of the compressed payload.
type Data struct {
	StreamID    uint32
	Seq         int
	TotalChunks int
	Chunk       []byte
}

// StreamID returns the id for a compressed payload.
func StreamID(compressed []byte) uint32 { return crc32.ChecksumIEEE(compressed) }

// NumChunks reports how many data frames a compressed payload of n bytes needs.
func NumChunks(n int) int {
	if n <= 0 {
		return 1
	}
	return (n + ChunkSize - 1) / ChunkSize
}

// EncodeHeader renders a header frame as base64 text for a QR code.
func EncodeHeader(h Header) string {
	buf := make([]byte, 13)
	buf[0] = kindHeader
	binary.BigEndian.PutUint32(buf[1:], h.StreamID)
	binary.BigEndian.PutUint32(buf[5:], uint32(h.TotalChunks))
	binary.BigEndian.PutUint32(buf[9:], uint32(h.OrigLen))
	return b64.EncodeToString(buf)
}

// EncodeData renders data frame seq (0-based) of compressed as base64 text.
func EncodeData(streamID uint32, seq int, compressed []byte) string {
	total := NumChunks(len(compressed))
	start := seq * ChunkSize
	end := start + ChunkSize
	if end > len(compressed) {
		end = len(compressed)
	}
	chunk := compressed[start:end]

	buf := make([]byte, 13+len(chunk))
	buf[0] = kindData
	binary.BigEndian.PutUint32(buf[1:], streamID)
	binary.BigEndian.PutUint32(buf[5:], uint32(seq))
	binary.BigEndian.PutUint32(buf[9:], uint32(total))
	copy(buf[13:], chunk)
	return b64.EncodeToString(buf)
}

// ErrNotFrame is returned when text is not a qr-clip frame.
var ErrNotFrame = errors.New("wire: not a qr-clip frame")

// Frame is a decoded header or data frame; exactly one of H/D is non-nil.
type Frame struct {
	H *Header
	D *Data
}

// Decode parses base64 QR text into a Frame.
func Decode(text string) (Frame, error) {
	raw, err := b64.DecodeString(text)
	if err != nil || len(raw) < 13 {
		return Frame{}, ErrNotFrame
	}
	switch raw[0] {
	case kindHeader:
		return Frame{H: &Header{
			StreamID:    binary.BigEndian.Uint32(raw[1:]),
			TotalChunks: int(binary.BigEndian.Uint32(raw[5:])),
			OrigLen:     int(binary.BigEndian.Uint32(raw[9:])),
		}}, nil
	case kindData:
		return Frame{D: &Data{
			StreamID:    binary.BigEndian.Uint32(raw[1:]),
			Seq:         int(binary.BigEndian.Uint32(raw[5:])),
			TotalChunks: int(binary.BigEndian.Uint32(raw[9:])),
			Chunk:       raw[13:],
		}}, nil
	default:
		return Frame{}, ErrNotFrame
	}
}

// Reassemble concatenates chunks[0..total-1] in order. Missing reports which
// indices are absent; when non-empty the returned payload is incomplete.
func Reassemble(chunks map[int][]byte, total int) (payload []byte, missing []int) {
	for i := 0; i < total; i++ {
		c, ok := chunks[i]
		if !ok {
			missing = append(missing, i)
			continue
		}
		payload = append(payload, c...)
	}
	return payload, missing
}
