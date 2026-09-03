// Package wire defines the QR frame format shared by qr-send and qr-recv.
//
// A payload is zstd-compressed, then split into fixed-size chunks. Two frame
// kinds cross the screen, each rendered as one QR code and base64-encoded so the
// QR carries only ASCII (8-bit-safe across encoders/decoders):
//
//	header : 'H' streamID(4) totalChunks(4) origLen(4) compLen(4)
//	data   : 'D' streamID(4) seq(4) totalChunks(4) chunkBytes[ChunkSize]
//
// Every frame is padded to the SAME byte length, so every QR ends up the same
// version/size — the sender can tile a grid of them and the picture never
// "zooms" as frames change. The last data chunk is zero-padded; the receiver
// trims the reassembled payload back to compLen before decompressing.
//
// streamID is crc32(compressed payload); it lets the receiver lock onto one
// send and ignore frames from a different one. The sender emits a header every
// screen so a late receiver syncs immediately.
package wire

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
)

// DefaultChunkSize is the compressed bytes per data frame when the sender does
// not override it. Smaller = lower QR version = fits a smaller terminal.
const DefaultChunkSize = 128

const (
	kindHeader = 'H'
	kindData   = 'D'
	dataHdr    = 13 // kind byte + 3 uint32
)

var b64 = base64.StdEncoding

// Header describes a stream. CompLen is all the receiver needs to trim the
// zero-padding off the last chunk after reassembly.
type Header struct {
	StreamID    uint32
	TotalChunks int
	OrigLen     int // uncompressed length
	CompLen     int // compressed length
	Cycle       int // sender's loop counter — increments each full pass
}

// Data is one chunk of the compressed payload (all chunks equal length; the
// final one is zero-padded).
type Data struct {
	StreamID    uint32
	Seq         int
	TotalChunks int
	Chunk       []byte
}

// StreamID returns the id for a compressed payload.
func StreamID(compressed []byte) uint32 { return crc32.ChecksumIEEE(compressed) }

// Stream encodes one compressed payload into frames of a chosen chunk size.
type Stream struct {
	ID        uint32
	comp      []byte
	chunkSize int
}

// NewStream prepares comp for framing. chunkSize <= 0 uses DefaultChunkSize.
func NewStream(comp []byte, chunkSize int) Stream {
	if chunkSize <= 0 {
		chunkSize = DefaultChunkSize
	}
	return Stream{ID: StreamID(comp), comp: comp, chunkSize: chunkSize}
}

// NumChunks is how many data frames the stream needs.
func (s Stream) NumChunks() int {
	if len(s.comp) <= 0 {
		return 1
	}
	return (len(s.comp) + s.chunkSize - 1) / s.chunkSize
}

func (s Stream) frameLen() int { return dataHdr + s.chunkSize }

const headerFixed = 21 // kind + 5 uint32

// Header renders the header frame for the given cycle as base64 QR text.
func (s Stream) Header(origLen, cycle int) string {
	n := s.frameLen()
	if n < headerFixed {
		n = headerFixed
	}
	buf := make([]byte, n) // zero-padded to match data frames
	buf[0] = kindHeader
	binary.BigEndian.PutUint32(buf[1:], s.ID)
	binary.BigEndian.PutUint32(buf[5:], uint32(s.NumChunks()))
	binary.BigEndian.PutUint32(buf[9:], uint32(origLen))
	binary.BigEndian.PutUint32(buf[13:], uint32(len(s.comp)))
	binary.BigEndian.PutUint32(buf[17:], uint32(cycle))
	return b64.EncodeToString(buf)
}

// Data renders data frame seq (0-based) as base64 QR text.
func (s Stream) Data(seq int) string {
	start := seq * s.chunkSize
	end := start + s.chunkSize
	if end > len(s.comp) {
		end = len(s.comp)
	}
	buf := make([]byte, s.frameLen()) // zero-padded tail for the last chunk
	buf[0] = kindData
	binary.BigEndian.PutUint32(buf[1:], s.ID)
	binary.BigEndian.PutUint32(buf[5:], uint32(seq))
	binary.BigEndian.PutUint32(buf[9:], uint32(s.NumChunks()))
	if start < len(s.comp) {
		copy(buf[dataHdr:], s.comp[start:end])
	}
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
	if err != nil || len(raw) < dataHdr {
		return Frame{}, ErrNotFrame
	}
	switch raw[0] {
	case kindHeader:
		if len(raw) < headerFixed {
			return Frame{}, ErrNotFrame
		}
		return Frame{H: &Header{
			StreamID:    binary.BigEndian.Uint32(raw[1:]),
			TotalChunks: int(binary.BigEndian.Uint32(raw[5:])),
			OrigLen:     int(binary.BigEndian.Uint32(raw[9:])),
			CompLen:     int(binary.BigEndian.Uint32(raw[13:])),
			Cycle:       int(binary.BigEndian.Uint32(raw[17:])),
		}}, nil
	case kindData:
		return Frame{D: &Data{
			StreamID:    binary.BigEndian.Uint32(raw[1:]),
			Seq:         int(binary.BigEndian.Uint32(raw[5:])),
			TotalChunks: int(binary.BigEndian.Uint32(raw[9:])),
			Chunk:       raw[dataHdr:], // whatever chunk size the sender chose
		}}, nil
	default:
		return Frame{}, ErrNotFrame
	}
}

// Reassemble concatenates chunks[0..total-1]. Each stored chunk is ChunkSize
// bytes; the caller trims the result to the header's CompLen. Missing reports
// absent indices; when non-empty the payload is incomplete.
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
