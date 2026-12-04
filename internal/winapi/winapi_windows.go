//go:build windows

// Package winapi holds the few raw Win32 calls qr-clip needs for its windows,
// hotkey and console handling, without cgo.
package winapi

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	comctl32 = windows.NewLazySystemDLL("comctl32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	pRegisterClassExW              = user32.NewProc("RegisterClassExW")
	pCreateWindowExW               = user32.NewProc("CreateWindowExW")
	pDefWindowProcW                = user32.NewProc("DefWindowProcW")
	pDestroyWindow                 = user32.NewProc("DestroyWindow")
	pGetMessageW                   = user32.NewProc("GetMessageW")
	pTranslateMessage              = user32.NewProc("TranslateMessage")
	pDispatchMessageW              = user32.NewProc("DispatchMessageW")
	pIsDialogMessageW              = user32.NewProc("IsDialogMessageW")
	pPostMessageW                  = user32.NewProc("PostMessageW")
	pSendMessageW                  = user32.NewProc("SendMessageW")
	pPostQuitMessage               = user32.NewProc("PostQuitMessage")
	pShowWindow                    = user32.NewProc("ShowWindow")
	pSetForegroundWindow           = user32.NewProc("SetForegroundWindow")
	pInvalidateRect                = user32.NewProc("InvalidateRect")
	pBeginPaint                    = user32.NewProc("BeginPaint")
	pEndPaint                      = user32.NewProc("EndPaint")
	pFillRect                      = user32.NewProc("FillRect")
	pLoadCursorW                   = user32.NewProc("LoadCursorW")
	pGetCursorPos                  = user32.NewProc("GetCursorPos")
	pMonitorFromPoint              = user32.NewProc("MonitorFromPoint")
	pGetMonitorInfoW               = user32.NewProc("GetMonitorInfoW")
	pRegisterHotKey                = user32.NewProc("RegisterHotKey")
	pUnregisterHotKey              = user32.NewProc("UnregisterHotKey")
	pSetWindowTextW                = user32.NewProc("SetWindowTextW")
	pGetDpiForSystem               = user32.NewProc("GetDpiForSystem")
	pSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	pSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	pGetStockObject                = gdi32.NewProc("GetStockObject")
	pSetDIBitsToDevice             = gdi32.NewProc("SetDIBitsToDevice")
	pDragAcceptFiles               = shell32.NewProc("DragAcceptFiles")
	pDragQueryFileW                = shell32.NewProc("DragQueryFileW")
	pDragFinish                    = shell32.NewProc("DragFinish")
	pInitCommonControlsEx          = comctl32.NewProc("InitCommonControlsEx")
	pGetConsoleWindow              = kernel32.NewProc("GetConsoleWindow")
	pGetConsoleProcessList         = kernel32.NewProc("GetConsoleProcessList")
	pFreeConsole                   = kernel32.NewProc("FreeConsole")
)

// Messages, styles and flags used by qr-clip.
const (
	WM_DESTROY     = 0x0002
	WM_SIZE        = 0x0005
	WM_PAINT       = 0x000F
	WM_CLOSE       = 0x0010
	WM_ERASEBKGND  = 0x0014
	WM_SETFONT     = 0x0030
	WM_KEYDOWN     = 0x0100
	WM_CHAR        = 0x0102
	WM_COMMAND     = 0x0111
	WM_TIMER       = 0x0113
	WM_HOTKEY      = 0x0312
	WM_DROPFILES   = 0x0233
	WM_USER        = 0x0400
	WS_POPUP       = 0x80000000
	WS_VISIBLE     = 0x10000000
	WS_CHILD       = 0x40000000
	WS_TABSTOP     = 0x00010000
	WS_CAPTION     = 0x00C00000
	WS_SYSMENU     = 0x00080000
	WS_MINIMIZEBOX = 0x00020000
	WS_EX_ACCEPT   = 0x00000010 // WS_EX_ACCEPTFILES
	BS_DEFPUSH     = 0x00000001
	BS_AUTOCHECK   = 0x00000003
	BM_GETCHECK    = 0x00F0
	BM_SETCHECK    = 0x00F1
	HKM_SETHOTKEY  = 0x0401
	HKM_GETHOTKEY  = 0x0402
	SW_SHOW        = 5
	SW_HIDE        = 0
	MOD_ALT        = 0x1
	MOD_CONTROL    = 0x2
	MOD_SHIFT      = 0x4
	MOD_NOREPEAT   = 0x4000
	HOTKEYF_SHIFT  = 0x1
	HOTKEYF_CTRL   = 0x2
	HOTKEYF_ALT    = 0x4
	VK_DELETE      = 0x2E
	CW_USEDEFAULT  = 0x80000000
)

type Point struct{ X, Y int32 }

type Rect struct{ Left, Top, Right, Bottom int32 }

type Msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      Point
	private uint32
}

type wndClassEx struct {
	size       uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   uintptr
	icon       uintptr
	cursor     uintptr
	background uintptr
	menuName   *uint16
	className  *uint16
	iconSm     uintptr
}

type paintStruct struct {
	hdc       uintptr
	erase     int32
	rcPaint   Rect
	restore   int32
	incUpdate int32
	reserved  [32]byte
}

type monitorInfo struct {
	size    uint32
	monitor Rect
	work    Rect
	flags   uint32
}

type bitmapInfoHeader struct {
	size          uint32
	width         int32
	height        int32
	planes        uint16
	bitCount      uint16
	compression   uint32
	sizeImage     uint32
	xPelsPerMeter int32
	yPelsPerMeter int32
	clrUsed       uint32
	clrImportant  uint32
}

func init() {
	// Without this Windows scales our windows and screenshots for high-DPI
	// displays, which blurs every QR module.
	if pSetProcessDpiAwarenessContext.Find() == nil {
		pSetProcessDpiAwarenessContext.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2 (-4)
	} else if pSetProcessDPIAware.Find() == nil {
		pSetProcessDPIAware.Call()
	}
	// ANSI colours and cursor control for the terminal views
	for _, h := range []windows.Handle{windows.Stdout, windows.Stderr} {
		var mode uint32
		if windows.GetConsoleMode(h, &mode) == nil {
			windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
		}
	}
}

func str(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

// RegisterClass registers a window class with proc as its window procedure.
func RegisterClass(name string, proc func(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr) error {
	cb := syscall.NewCallback(func(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
		return proc(hwnd, msg, wp, lp)
	})
	cursor, _, _ := pLoadCursorW.Call(0, 32512) // IDC_ARROW
	brush, _, _ := pGetStockObject.Call(0)      // WHITE_BRUSH
	wc := wndClassEx{
		wndProc: cb, cursor: cursor, background: brush,
		className: str(name),
	}
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return err
	}
	return nil
}

// CreateWindow wraps CreateWindowExW.
func CreateWindow(exStyle uint32, class, title string, style uint32, x, y, w, h int32, parent, id uintptr) (uintptr, error) {
	r, _, err := pCreateWindowExW.Call(uintptr(exStyle), uintptr(unsafe.Pointer(str(class))),
		uintptr(unsafe.Pointer(str(title))), uintptr(style),
		uintptr(x), uintptr(y), uintptr(w), uintptr(h), parent, id, 0, 0)
	if r == 0 {
		return 0, err
	}
	return r, nil
}

func DefWindowProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

func DestroyWindow(hwnd uintptr) { pDestroyWindow.Call(hwnd) }
func PostQuitMessage()           { pPostQuitMessage.Call(0) }
func ShowWindow(hwnd uintptr, cmd int) {
	pShowWindow.Call(hwnd, uintptr(cmd))
}
func SetForeground(hwnd uintptr) { pSetForegroundWindow.Call(hwnd) }
func Invalidate(hwnd uintptr)    { pInvalidateRect.Call(hwnd, 0, 0) }
func PostMessage(hwnd uintptr, msg uint32, wp, lp uintptr) {
	pPostMessageW.Call(hwnd, uintptr(msg), wp, lp)
}
func SendMessage(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	r, _, _ := pSendMessageW.Call(hwnd, uintptr(msg), wp, lp)
	return r
}
func SetText(hwnd uintptr, s string) {
	pSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(str(s))))
}

// DefaultFont is the stock GUI font, for WM_SETFONT on child controls.
func DefaultFont() uintptr { f, _, _ := pGetStockObject.Call(17); return f } // DEFAULT_GUI_FONT

// MessageLoop pumps messages until WM_QUIT. dialog, if non-zero, gets
// keyboard navigation (Tab, Enter) between its controls.
func MessageLoop(dialog uintptr) {
	var m Msg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		if dialog != 0 {
			if r, _, _ := pIsDialogMessageW.Call(dialog, uintptr(unsafe.Pointer(&m))); r != 0 {
				continue
			}
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// CursorMonitor is the rectangle of the monitor under the mouse pointer.
func CursorMonitor() Rect {
	var p Point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	mon, _, _ := pMonitorFromPoint.Call(uintptr(uint32(p.X))|uintptr(uint32(p.Y))<<32, 2) // NEAREST
	mi := monitorInfo{}
	mi.size = uint32(unsafe.Sizeof(mi))
	pGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi)))
	return mi.monitor
}

// DPI is the system DPI (96 = 100%).
func DPI() int {
	if pGetDpiForSystem.Find() == nil {
		if r, _, _ := pGetDpiForSystem.Call(); r > 0 {
			return int(r)
		}
	}
	return 96
}

// Paint handles WM_PAINT: bgra is a w×h top-down image drawn at (x, y); the
// rest of the client area (cw×ch) is filled white.
func Paint(hwnd uintptr, bgra []byte, w, h, x, y, cw, ch int) {
	var ps paintStruct
	hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	white, _, _ := pGetStockObject.Call(0)
	fill := func(l, t, r, b int) {
		if r > l && b > t {
			rc := Rect{int32(l), int32(t), int32(r), int32(b)}
			pFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), white)
		}
	}
	if len(bgra) < w*h*4 || w <= 0 || h <= 0 {
		fill(0, 0, cw, ch)
		return
	}
	// only the margins: clearing under the image would flash white
	fill(0, 0, cw, y)
	fill(0, y+h, cw, ch)
	fill(0, y, x, y+h)
	fill(x+w, y, cw, y+h)
	bi := bitmapInfoHeader{width: int32(w), height: -int32(h), planes: 1, bitCount: 32}
	bi.size = uint32(unsafe.Sizeof(bi))
	pSetDIBitsToDevice.Call(hdc, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0, 0, 0, uintptr(h),
		uintptr(unsafe.Pointer(&bgra[0])), uintptr(unsafe.Pointer(&bi)), 0)
}

// AcceptDrops lets files be dragged onto hwnd (WM_DROPFILES).
func AcceptDrops(hwnd uintptr) { pDragAcceptFiles.Call(hwnd, 1) }

// DroppedPaths reads and releases a WM_DROPFILES handle.
func DroppedPaths(hdrop uintptr) []string {
	defer pDragFinish.Call(hdrop)
	n, _, _ := pDragQueryFileW.Call(hdrop, 0xFFFFFFFF, 0, 0)
	var paths []string
	for i := uintptr(0); i < n; i++ {
		l, _, _ := pDragQueryFileW.Call(hdrop, i, 0, 0)
		buf := make([]uint16, l+1)
		pDragQueryFileW.Call(hdrop, i, uintptr(unsafe.Pointer(&buf[0])), l+1)
		paths = append(paths, windows.UTF16ToString(buf))
	}
	return paths
}

// InitHotkeyControl loads the common-controls hotkey class (msctls_hotkey32).
func InitHotkeyControl() {
	icc := struct{ size, classes uint32 }{8, 0x40} // ICC_HOTKEY_CLASS
	pInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icc)))
}

// RegisterHotKey binds a system-wide hotkey to the calling thread (hwnd 0).
func RegisterHotKey(id int, mods, vk uint32) error {
	if r, _, err := pRegisterHotKey.Call(0, uintptr(id), uintptr(mods|MOD_NOREPEAT), uintptr(vk)); r == 0 {
		return err
	}
	return nil
}

func UnregisterHotKey(id int) { pUnregisterHotKey.Call(0, uintptr(id)) }

// OwnConsole reports whether this process is alone on its console, i.e. it
// was started from Explorer (double-click, drag onto the .exe) rather than
// from a terminal.
func OwnConsole() bool {
	if w, _, _ := pGetConsoleWindow.Call(); w == 0 {
		return false
	}
	var ids [4]uint32
	n, _, _ := pGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&ids[0])), 4)
	return n == 1
}

// ReleaseConsole detaches from the console, closing a console window that
// only this process was using.
func ReleaseConsole() { pFreeConsole.Call() }

const WM_CTLCOLORSTATIC = 0x0138

// WhiteBrush is the stock white brush (for WM_CTLCOLORSTATIC).
func WhiteBrush() uintptr { b, _, _ := pGetStockObject.Call(0); return b }

// HotkeyLoop pumps the calling thread's queue, calling fn for each WM_HOTKEY
// registered with RegisterHotKey, until WM_QUIT.
func HotkeyLoop(fn func(id int)) {
	var m Msg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		if m.Message == WM_HOTKEY {
			fn(int(m.WParam))
			continue
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}
