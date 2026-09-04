// Package archive packs a directory into an uncompressed tar stream and unpacks
// one back to disk. Compression is qr-clip's job (zstd, one pass over the tar).
package archive

import (
	"archive/tar"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Pack tars one directory (kept for callers that want just that).
func Pack(dir string) ([]byte, error) { return PackPaths([]string{dir}) }

// PackPaths tars each path — a file or a directory — into one stream. Every
// entry name is prefixed with the path's base name, so a file "docs/a.txt" is
// stored as "a.txt" and a dir "./proj" as "proj/…"; unpacking into a target
// directory drops them all there. Duplicate base names are disambiguated with a
// "-2", "-3" … suffix.
func PackPaths(paths []string) ([]byte, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("no paths to pack")
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	seen := map[string]int{}

	for _, p := range paths {
		p = filepath.Clean(p)
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}

		base := filepath.Base(p)
		if base == "." || base == string(os.PathSeparator) {
			return nil, fmt.Errorf("cannot pack %q", p)
		}
		if n := seen[base]; n > 0 {
			ext := filepath.Ext(base)
			base = strings.TrimSuffix(base, ext) + fmt.Sprintf("-%d", n+1) + ext
		}
		seen[filepath.Base(p)]++

		if !info.IsDir() {
			if err := writeEntry(tw, p, base, info); err != nil {
				return nil, err
			}
			continue
		}
		err = filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(p, path)
			if err != nil {
				return err
			}
			name := filepath.ToSlash(filepath.Join(base, rel))
			fi, err := d.Info()
			if err != nil {
				return err
			}
			return writeEntry(tw, path, name, fi)
		})
		if err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writeEntry writes one file or directory into tw under name.
func writeEntry(tw *tar.Writer, path, name string, fi fs.FileInfo) error {
	if fi.Mode()&fs.ModeSymlink != 0 {
		return nil // skip symlinks
	}
	hdr, err := tar.FileInfoHeader(fi, "")
	if err != nil {
		return err
	}
	hdr.Name = filepath.ToSlash(name)
	if fi.IsDir() {
		hdr.Name += "/"
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	if fi.IsDir() {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(tw, f)
	return err
}

// Unpack writes the tar stream under outDir. It rejects entries that would
// escape outDir. Returns the number of files written.
func Unpack(data []byte, outDir string) (int, error) {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return 0, err
	}
	root, err := filepath.Abs(outDir)
	if err != nil {
		return 0, err
	}

	tr := tar.NewReader(bytes.NewReader(data))
	files := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return files, nil
		}
		if err != nil {
			return files, err
		}

		clean := filepath.Clean(filepath.FromSlash(hdr.Name))
		if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) || filepath.IsAbs(clean) {
			return files, fmt.Errorf("unsafe path in archive: %q", hdr.Name)
		}
		dst := filepath.Join(root, clean)
		if dst != root && !strings.HasPrefix(dst, root+string(os.PathSeparator)) {
			return files, fmt.Errorf("unsafe path in archive: %q", hdr.Name)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return files, err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return files, err
			}
			f, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
			if err != nil {
				// existing file may be read-only or a dir — replace it
				os.RemoveAll(dst)
				f, err = os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
				if err != nil {
					return files, err
				}
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return files, err
			}
			f.Close()
			files++
		}
	}
}
