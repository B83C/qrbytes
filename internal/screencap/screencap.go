// Package screencap grabs the screen contents as an image, one output/monitor
// at a time so small QR codes aren't lost in a merged multi-head shot.
//
// Backends: Linux shells out to grim (Wayland); Windows uses the Win32
// BitBlt path via kbinani/screenshot. Each provides Available, Outputs and Grab.
package screencap

import "time"

// GrabTimeout bounds a single screenshot.
var GrabTimeout = 3 * time.Second
