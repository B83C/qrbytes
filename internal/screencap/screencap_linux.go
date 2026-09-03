//go:build linux

// Linux backend: shell out to `grim` (PPM on stdout, no temp file) under a hard
// context deadline, one screenshot per output.
package screencap

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os/exec"
	"strconv"
	"time"
)

// Available reports whether a screenshot backend is usable.
func Available() error {
	if _, err := exec.LookPath("grim"); err != nil {
		return fmt.Errorf("grim not found on PATH: %w", err)
	}
	return nil
}

// Outputs lists the compositor's output names, so the receiver can screenshot
// each monitor separately instead of one giant merged image (grim's default on
// a multi-head layout, where small QR codes get lost). Falls back to a single
// empty name meaning "the whole layout".
func Outputs(ctx context.Context) []string {
	if _, err := exec.LookPath("niri"); err == nil {
		c, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if b, err := exec.CommandContext(c, "niri", "msg", "--json", "outputs").Output(); err == nil {
			var m map[string]struct {
				Logical *json.RawMessage `json:"logical"`
			}
			if json.Unmarshal(b, &m) == nil && len(m) > 0 {
				names := make([]string, 0, len(m))
				for k, v := range m {
					if v.Logical != nil { // skip powered-off outputs
						names = append(names, k)
					}
				}
				if len(names) > 0 {
					return names
				}
			}
		}
	}
	return []string{""}
}

// Grab screenshots one output (empty name = the whole layout).
func Grab(ctx context.Context, output string) (image.Image, error) {
	ctx, cancel := context.WithTimeout(ctx, GrabTimeout)
	defer cancel()

	args := []string{"-t", "ppm"}
	if output != "" {
		args = append(args, "-o", output)
	}
	args = append(args, "-")
	cmd := exec.CommandContext(ctx, "grim", args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("grim timed out after %s", GrabTimeout)
		}
		return nil, fmt.Errorf("grim: %v: %s", err, bytes.TrimSpace(errb.Bytes()))
	}

	b := out.Bytes()
	if img, err := decodeP6(b); err == nil {
		return img, nil
	}
	// some builds ignore -t and emit PNG
	if img, err := png.Decode(bytes.NewReader(b)); err == nil {
		return img, nil
	}
	return nil, fmt.Errorf("grim produced %d bytes in an unrecognised format", len(b))
}

// decodeP6 parses a binary PPM (P6) stream.
func decodeP6(b []byte) (image.Image, error) {
	r := bufio.NewReader(bytes.NewReader(b))
	magic, err := readToken(r)
	if err != nil || magic != "P6" {
		return nil, fmt.Errorf("not P6")
	}
	w, err := readIntToken(r)
	if err != nil {
		return nil, err
	}
	h, err := readIntToken(r)
	if err != nil {
		return nil, err
	}
	maxv, err := readIntToken(r)
	if err != nil {
		return nil, err
	}
	if maxv != 255 {
		return nil, fmt.Errorf("unsupported maxval %d", maxv)
	}
	if _, err := r.ReadByte(); err != nil { // single whitespace after header
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	row := make([]byte, w*3)
	for y := 0; y < h; y++ {
		if _, err := io.ReadFull(r, row); err != nil {
			return nil, err
		}
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{row[x*3], row[x*3+1], row[x*3+2], 255})
		}
	}
	return img, nil
}

func readToken(r *bufio.Reader) (string, error) {
	// skip whitespace and #comments
	for {
		c, err := r.ReadByte()
		if err != nil {
			return "", err
		}
		if c == '#' {
			for {
				cc, err := r.ReadByte()
				if err != nil {
					return "", err
				}
				if cc == '\n' {
					break
				}
			}
			continue
		}
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			continue
		}
		var sb []byte
		sb = append(sb, c)
		for {
			cc, err := r.ReadByte()
			if err != nil {
				return string(sb), nil
			}
			if cc == ' ' || cc == '\t' || cc == '\n' || cc == '\r' {
				_ = r.UnreadByte()
				return string(sb), nil
			}
			sb = append(sb, cc)
		}
	}
}

func readIntToken(r *bufio.Reader) (int, error) {
	t, err := readToken(r)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(t)
}
