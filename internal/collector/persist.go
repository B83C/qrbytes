package collector

import (
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// state file format (gzip-wrapped):
//
//	magic "QRC1"
//	uint32 streamID
//	uint32 total, origLen, compLen; int32 mode
//	uint32 chunkSize
//	repeated: uint32 seq, uint32 len, len bytes
const stateMagic = "QRC1"

// StateDir returns the directory qr-clip keeps partial-transfer state in,
// creating it: $XDG_STATE_HOME (or ~/.local/state) on unix, %LOCALAPPDATA%
// (or ~/AppData/Local) on Windows.
func StateDir() (string, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" && runtime.GOOS == "windows" {
		base = os.Getenv("LOCALAPPDATA")
	}
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if runtime.GOOS == "windows" {
			base = filepath.Join(home, "AppData", "Local")
		} else {
			base = filepath.Join(home, ".local", "state")
		}
	}
	dir := filepath.Join(base, "qr-clip")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func statePath(dir string, id uint32) string {
	return filepath.Join(dir, fmt.Sprintf("%08x.qrc", id))
}

// Save writes the collector's received chunks to <dir>/<streamID>.qrc so a
// later run against the same payload can resume. No-op until a header is known.
func (c *Collector) Save(dir string) error {
	if !c.haveHeader || c.StreamID == 0 || c.whole != nil {
		return nil
	}
	tmp := statePath(dir, c.StreamID) + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(f)

	var hdr [4 + 4*4 + 4 + 4]byte
	copy(hdr[0:], stateMagic)
	binary.BigEndian.PutUint32(hdr[4:], c.StreamID)
	binary.BigEndian.PutUint32(hdr[8:], uint32(c.Total))
	binary.BigEndian.PutUint32(hdr[12:], uint32(c.OrigLen))
	binary.BigEndian.PutUint32(hdr[16:], uint32(c.CompLen))
	binary.BigEndian.PutUint32(hdr[20:], uint32(c.Mode))
	binary.BigEndian.PutUint32(hdr[24:], uint32(c.chunkSize))
	if _, err := gz.Write(hdr[:]); err != nil {
		gz.Close()
		f.Close()
		return err
	}
	var rec [8]byte
	for seq, b := range c.chunks {
		binary.BigEndian.PutUint32(rec[0:], uint32(seq))
		binary.BigEndian.PutUint32(rec[4:], uint32(len(b)))
		if _, err := gz.Write(rec[:]); err != nil {
			gz.Close()
			f.Close()
			return err
		}
		if _, err := gz.Write(b); err != nil {
			gz.Close()
			f.Close()
			return err
		}
	}
	if err := gz.Close(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, statePath(dir, c.StreamID))
}

// LoadInto merges any saved chunks for the just-latched stream into c. It only
// merges when the saved framing matches (same streamID AND same total-chunk
// count — the sender may have picked a different chunk size this run, which
// would shift every seq). Missing / stale state is silently ignored.
func LoadInto(c *Collector, dir string, streamID uint32) (restored int) {
	f, err := os.Open(statePath(dir, streamID))
	if err != nil {
		return 0
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return 0
	}
	defer gz.Close()

	hdr := make([]byte, 4+4*4+4+4)
	if _, err := io.ReadFull(gz, hdr); err != nil || string(hdr[0:4]) != stateMagic {
		return 0
	}
	if binary.BigEndian.Uint32(hdr[4:]) != streamID {
		return 0
	}
	total := int(binary.BigEndian.Uint32(hdr[8:]))
	if c.Total != 0 && total != c.Total {
		return 0 // different chunk size this run — seqs don't line up
	}
	// fill in fields we may not have from a lone data frame
	if c.Total == 0 {
		c.Total = total
	}
	if c.OrigLen == 0 {
		c.OrigLen = int(binary.BigEndian.Uint32(hdr[12:]))
	}
	if c.CompLen == 0 {
		c.CompLen = int(binary.BigEndian.Uint32(hdr[16:]))
	}
	c.Mode = int(binary.BigEndian.Uint32(hdr[20:]))
	if c.chunkSize == 0 {
		c.chunkSize = int(binary.BigEndian.Uint32(hdr[24:]))
	}

	var rec [8]byte
	for {
		if _, err := io.ReadFull(gz, rec[:]); err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
				return restored
			}
			return restored
		}
		seq := int(binary.BigEndian.Uint32(rec[0:]))
		n := int(binary.BigEndian.Uint32(rec[4:]))
		if n < 0 || n > 1<<20 {
			return restored
		}
		buf := make([]byte, n)
		if _, err := io.ReadFull(gz, buf); err != nil {
			return restored
		}
		if seq >= 0 && seq < c.Total {
			if _, dup := c.chunks[seq]; !dup {
				c.chunks[seq] = buf
				restored++
			}
		}
	}
}

// PruneState deletes state files older than maxAge.
func PruneState(dir string, maxAge time.Duration) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cut := time.Now().Add(-maxAge)
	for _, e := range ents {
		if filepath.Ext(e.Name()) != ".qrc" {
			continue
		}
		if fi, err := e.Info(); err == nil && fi.ModTime().Before(cut) {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}
