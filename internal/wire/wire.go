// Package wire defines the QR frame format shared by qr-send and qr-recv.
//
// A payload is zstd-compressed, split into equal-size chunks, and each frame is
// base64-encoded so the QR carries only ASCII (8-bit-safe across encoders):
//
//	header : 'H' streamID(4) totalChunks(4) origLen(4) compLen(4) cycle(4)
//	data   : 'D' streamID(4) seq(4) totalChunks(4) chunk[chunkSize]
//
// Every frame is padded to the same byte length, so every QR is the same
// version/size and the sender can tile a grid without it "zooming". The final
// data chunk is zero-padded; the receiver trims the reassembly to compLen.
//
// streamID = crc32(compressed) — the receiver locks onto the first stream and
// ignores others. cycle is the sender's loop counter, so the receiver knows how
// many full passes have gone by without guessing from frame order.
package wire

import (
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
	kindWhole  = 'W' // entire payload in one QR
	dataHdr    = 13  // kind byte + 3 uint32
	wholeHdr   = 13  // 'W' + streamID + origLen + mode

	// WholeMax is the largest compressed payload that fits one QR frame
	// (version 40, EC level Low, byte mode = 2953 bytes, minus the 13-byte header).
	WholeMax = 2953 - wholeHdr
)

// Payload modes.
const (
	ModeText    = 0 // decompressed bytes go to the clipboard
	ModeArchive = 1 // decompressed bytes are a tar stream to extract
)

// Header describes a stream. CompLen is all the receiver needs to trim the
// zero-padding off the last chunk after reassembly.
type Header struct {
	StreamID    uint32
	TotalChunks int
	OrigLen     int // uncompressed length
	CompLen     int // compressed length
	Cycle       int // sender's loop counter — increments each full pass
	Mode        int // ModeText | ModeArchive
}

// Data is one chunk of the compressed payload (all chunks equal length; the
// final one is zero-padded).
type Data struct {
	StreamID    uint32
	Seq         int
	TotalChunks int
	Chunk       []byte
}

// Whole is the entire compressed payload in a single frame.
type Whole struct {
	StreamID uint32
	OrigLen  int
	Mode     int
	Comp     []byte
}

// EncodeWhole renders the whole compressed payload as one base64 QR frame.
// ok is false if it is too big for a single QR (use a Stream instead).
func EncodeWhole(comp []byte, origLen, mode int) (text string, ok bool) {
	if len(comp) > WholeMax {
		return "", false
	}
	buf := make([]byte, wholeHdr+len(comp))
	buf[0] = kindWhole
	binary.BigEndian.PutUint32(buf[1:], StreamID(comp))
	binary.BigEndian.PutUint32(buf[5:], uint32(origLen))
	binary.BigEndian.PutUint32(buf[9:], uint32(mode))
	copy(buf[wholeHdr:], comp)
	return string(buf), true
}

// StreamID returns the id for a compressed payload.
func StreamID(compressed []byte) uint32 { return crc32.ChecksumIEEE(compressed) }

// Stream encodes one compressed payload into frames of a chosen chunk size.
type Stream struct {
	ID        uint32
	Mode      int
	comp      []byte
	chunkSize int
}

// NewStream prepares comp for framing. chunkSize <= 0 uses DefaultChunkSize.
func NewStream(comp []byte, chunkSize, mode int) Stream {
	if chunkSize <= 0 {
		chunkSize = DefaultChunkSize
	}
	return Stream{ID: StreamID(comp), Mode: mode, comp: comp, chunkSize: chunkSize}
}

// ChunkSize is the compressed bytes carried per data frame.
func (s Stream) ChunkSize() int { return s.chunkSize }

// NumChunks is how many data frames the stream needs.
func (s Stream) NumChunks() int {
	if len(s.comp) <= 0 {
		return 1
	}
	return (len(s.comp) + s.chunkSize - 1) / s.chunkSize
}

func (s Stream) frameLen() int { return dataHdr + s.chunkSize }

const headerFixed = 25 // kind + 6 uint32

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
	binary.BigEndian.PutUint32(buf[21:], uint32(s.Mode))
	return string(buf)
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
	return string(buf)
}

// ErrNotFrame is returned when text is not a qr-clip frame.
var ErrNotFrame = errors.New("wire: not a qr-clip frame")

// Frame is a decoded frame; exactly one of H/D/W/R is non-nil.
type Frame struct {
	H *Header
	D *Data
	W *Whole
	R *Repair
}

// Decode parses base64 QR text into a Frame.
func Decode(text string) (Frame, error) {
	raw := []byte(text)
	if len(raw) < dataHdr {
		return Frame{}, ErrNotFrame
	}
	switch raw[0] {
	case kindWhole:
		return Frame{W: &Whole{
			StreamID: binary.BigEndian.Uint32(raw[1:]),
			OrigLen:  int(binary.BigEndian.Uint32(raw[5:])),
			Mode:     int(binary.BigEndian.Uint32(raw[9:])),
			Comp:     raw[wholeHdr:],
		}}, nil
	case kindRepair:
		return Frame{R: &Repair{
			StreamID:    binary.BigEndian.Uint32(raw[1:]),
			ID:          binary.BigEndian.Uint32(raw[5:]),
			TotalChunks: int(binary.BigEndian.Uint32(raw[9:])),
			Data:        raw[dataHdr:],
		}}, nil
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
			Mode:        int(binary.BigEndian.Uint32(raw[21:])),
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

// Reassemble concatenates chunks[0..total-1] in order. The caller trims the
// result to the header's CompLen. Missing reports absent indices; when
// non-empty the payload is incomplete.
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
