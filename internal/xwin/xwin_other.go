//go:build !linux && !windows

package xwin

import (
	"errors"
	"image"
)

type Window struct{}

func Open(title string) (*Window, error) { return nil, errors.New("xwin: Linux/X11 only") }
func (w *Window) Size() (int, int)       { return 0, 0 }
func (w *Window) Blit(img *image.RGBA)   {}
func (w *Window) Repaint()               {}
func (w *Window) Events() <-chan Event   { return nil }
func (w *Window) Err() error             { return nil }
func (w *Window) Close()                 {}

type Bar struct{}

func OpenBar(height int) (*Bar, error) { return nil, errors.New("xwin: Linux/X11 only") }
func (b *Bar) Set(have, total int)     {}
func (b *Bar) Close()                  {}
