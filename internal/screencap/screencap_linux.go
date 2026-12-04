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
	"image/png"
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
	src := bytes.NewReader(b)
	r := bufio.NewReader(src)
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
	// convert straight from b: per-pixel calls cost more than the grab itself
	pix := b[len(b)-src.Len()-r.Buffered():]
	if w <= 0 || h <= 0 || w > len(pix)/3/h {
		return nil, fmt.Errorf("truncated P6")
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, o := 0, 0; o < len(img.Pix); i, o = i+3, o+4 {
		img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = pix[i], pix[i+1], pix[i+2], 255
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
