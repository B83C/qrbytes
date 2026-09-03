//go:build windows

// Windows backend: kbinani/screenshot (Win32 BitBlt), one image per display.
package screencap

import (
	"context"
	"fmt"
	"image"
	"strconv"

	"github.com/kbinani/screenshot"
)

// Available reports whether any display can be captured.
func Available() error {
	if screenshot.NumActiveDisplays() < 1 {
		return fmt.Errorf("no active displays")
	}
	return nil
}

// Outputs lists display indices as strings ("0", "1", …).
func Outputs(ctx context.Context) []string {
	n := screenshot.NumActiveDisplays()
	if n < 1 {
		return []string{"0"}
	}
	out := make([]string, n)
	for i := range out {
		out[i] = strconv.Itoa(i)
	}
	return out
}

// Grab screenshots one display (name is its index; "" = display 0).
func Grab(ctx context.Context, output string) (image.Image, error) {
	idx := 0
	if output != "" {
		if n, err := strconv.Atoi(output); err == nil {
			idx = n
		}
	}
	if idx < 0 || idx >= screenshot.NumActiveDisplays() {
		return nil, fmt.Errorf("no display %d", idx)
	}

	type res struct {
		img *image.RGBA
		err error
	}
	ch := make(chan res, 1)
	go func() {
		img, err := screenshot.CaptureRect(screenshot.GetDisplayBounds(idx))
		ch <- res{img, err}
	}()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-ch:
		if r.err != nil {
			return nil, fmt.Errorf("capture display %d: %w", idx, r.err)
		}
		return r.img, nil
	}
}
