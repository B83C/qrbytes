//go:build windows

package xwin

import (
	"errors"
	"image"
	"runtime"
	"sync"

	"qr-clip/internal/winapi"
)

// Window is a borderless window covering the monitor under the mouse pointer.
type Window struct {
	hwnd   uintptr
	events chan Event
	done   chan struct{}

	mu     sync.Mutex
	w, h   int
	bgra   []byte
	iw, ih int
	closed bool
}

const className = "qr-clip-window"

var (
	regOnce sync.Once
	regErr  error
	byHwnd  sync.Map // hwnd -> *Window
	opening *Window  // set while CreateWindow runs, before hwnd is known
)

const msgClose = winapi.WM_USER + 1

func wndProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	v, ok := byHwnd.Load(hwnd)
	if !ok && opening != nil {
		byHwnd.Store(hwnd, opening)
		v, ok = opening, true
	}
	if !ok {
		return winapi.DefWindowProc(hwnd, msg, wp, lp)
	}
	w := v.(*Window)
	switch msg {
	case winapi.WM_ERASEBKGND:
		return 1 // WM_PAINT covers everything; erasing first would flicker
	case winapi.WM_PAINT:
		w.mu.Lock()
		bgra, iw, ih, cw, ch := w.bgra, w.iw, w.ih, w.w, w.h
		w.mu.Unlock()
		dw, dh := min(iw, cw), min(ih, ch)
		if dw < iw || dh < ih { // larger than the window: clip, keep the stride
			bgra = cropBGRA(bgra, iw, dw, dh)
		}
		winapi.Paint(hwnd, bgra, dw, dh, (cw-dw)/2, (ch-dh)/2, cw, ch)
		return 0
	case winapi.WM_SIZE:
		w.mu.Lock()
		w.w, w.h = int(lp&0xffff), int(lp>>16&0xffff)
		w.mu.Unlock()
		w.emit(Event{Kind: Resize}, true)
		return 0
	case winapi.WM_CHAR:
		r := rune(wp)
		if r == '\r' {
			r = '\n'
		}
		w.emit(Event{Kind: Key, Rune: r}, false)
		return 0
	case winapi.WM_KEYDOWN:
		if wp == winapi.VK_DELETE {
			w.emit(Event{Kind: Key, Rune: 0x7f}, false)
		}
	case winapi.WM_DROPFILES:
		if paths := winapi.DroppedPaths(wp); len(paths) > 0 {
			w.emit(Event{Kind: Drop, Paths: paths}, false)
		}
		return 0
	case winapi.WM_CLOSE:
		w.emit(Event{Kind: Close}, false)
		return 0
	case msgClose:
		winapi.DestroyWindow(hwnd)
		return 0
	case winapi.WM_DESTROY:
		byHwnd.Delete(hwnd)
		winapi.PostQuitMessage()
		return 0
	}
	return winapi.DefWindowProc(hwnd, msg, wp, lp)
}

func cropBGRA(src []byte, stride, w, h int) []byte {
	out := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		copy(out[y*w*4:(y+1)*w*4], src[y*stride*4:])
	}
	return out
}

// Open shows the window. Files dropped on it arrive as Drop events.
func Open(title string) (*Window, error) {
	regOnce.Do(func() { regErr = winapi.RegisterClass(className, wndProc) })
	if regErr != nil {
		return nil, regErr
	}
	w := &Window{events: make(chan Event, 64), done: make(chan struct{})}
	ready := make(chan error, 1)
	go func() {
		// a window belongs to the thread that made it and must pump there
		runtime.LockOSThread()
		mon := winapi.CursorMonitor()
		w.w, w.h = int(mon.Right-mon.Left), int(mon.Bottom-mon.Top)
		opening = w
		hwnd, err := winapi.CreateWindow(winapi.WS_EX_ACCEPT, className, title,
			winapi.WS_POPUP|winapi.WS_VISIBLE, mon.Left, mon.Top, mon.Right-mon.Left, mon.Bottom-mon.Top, 0, 0)
		opening = nil
		if err != nil {
			ready <- err
			return
		}
		w.hwnd = hwnd
		byHwnd.Store(hwnd, w)
		winapi.AcceptDrops(hwnd)
		winapi.SetForeground(hwnd)
		ready <- nil
		winapi.MessageLoop(0)
		close(w.done)
		w.emit(Event{Kind: Close}, false)
	}()
	if err := <-ready; err != nil {
		return nil, err
	}
	return w, nil
}

func (w *Window) Size() (int, int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.w, w.h
}

func (w *Window) Events() <-chan Event { return w.events }

func (w *Window) Err() error { return nil }

// Blit shows img centred; the rest of the window is white.
func (w *Window) Blit(img *image.RGBA) {
	if img == nil || img.Rect.Empty() {
		return
	}
	iw, ih := img.Rect.Dx(), img.Rect.Dy()
	bgra := make([]byte, iw*ih*4)
	for y := 0; y < ih; y++ {
		row := img.Pix[img.PixOffset(img.Rect.Min.X, img.Rect.Min.Y+y):]
		out := bgra[y*iw*4:]
		for x := 0; x < iw; x++ {
			out[x*4], out[x*4+1], out[x*4+2] = row[x*4+2], row[x*4+1], row[x*4]
		}
	}
	w.mu.Lock()
	w.bgra, w.iw, w.ih = bgra, iw, ih
	w.mu.Unlock()
	winapi.Invalidate(w.hwnd)
}

func (w *Window) Repaint() { winapi.Invalidate(w.hwnd) }

func (w *Window) Close() {
	w.mu.Lock()
	closed := w.closed
	w.closed = true
	w.mu.Unlock()
	if !closed {
		winapi.PostMessage(w.hwnd, msgClose, 0, 0)
		<-w.done
	}
}

// emit delivers e; droppable events (repaints) are skipped if the queue is full.
func (w *Window) emit(e Event, droppable bool) {
	if droppable {
		select {
		case w.events <- e:
		default:
		}
		return
	}
	select {
	case w.events <- e:
	case <-w.done:
	}
}

type Bar struct{}

func OpenBar(height int) (*Bar, error) { return nil, errors.New("xwin: progress line is X11 only") }
func (b *Bar) Set(have, total int)     {}
func (b *Bar) Close()                  {}
