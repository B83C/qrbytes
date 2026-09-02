// Package payload compresses and decompresses qr-clip payloads (zstd).
package payload

import (
	"bytes"
	"io"

	"github.com/klauspost/compress/zstd"
)

var (
	enc, _ = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBetterCompression))
	dec, _ = zstd.NewReader(nil)
)

// Compress returns src zstd-compressed.
func Compress(src []byte) []byte { return enc.EncodeAll(src, nil) }

// Decompress inverts Compress.
func Decompress(src []byte) ([]byte, error) {
	return dec.DecodeAll(src, nil)
}

// DecompressStream is used when the caller already has a reader.
func DecompressStream(r io.Reader) ([]byte, error) {
	zr, err := zstd.NewReader(r)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var b bytes.Buffer
	if _, err := io.Copy(&b, zr); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
