//go:build !linux && !windows

package screencap

import (
	"context"
	"fmt"
	"image"
)

func Available() error                       { return fmt.Errorf("screencap: unsupported platform") }
func Outputs(ctx context.Context) []string   { return []string{""} }
func Grab(context.Context, string) (image.Image, error) {
	return nil, fmt.Errorf("screencap: unsupported platform")
}
