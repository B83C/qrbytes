//go:build windows

package main

import "qr-clip/internal/winapi"

// launchedByDoubleClick: started from Explorer (double-click, or files dragged
// onto the .exe) rather than from a terminal.
func launchedByDoubleClick() bool { return winapi.OwnConsole() }

// releaseConsole closes the console window Explorer opened for us, once the
// graphical window has taken over. A terminal we were started from is kept.
func releaseConsole() {
	if winapi.OwnConsole() {
		winapi.ReleaseConsole()
	}
}
