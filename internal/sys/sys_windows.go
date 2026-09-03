//go:build windows

package sys

import (
	"os/exec"

	"github.com/atotto/clipboard"
)

// Copy puts data on the Windows clipboard.
func Copy(data []byte) error {
	return clipboard.WriteAll(string(data))
}

// Notify shows a transient toast via PowerShell; a no-op if that fails.
func Notify(body, icon string, timeoutMS int) {
	// BurntToast-free: a balloon tip through Windows Forms.
	ps := `
Add-Type -AssemblyName System.Windows.Forms
$n = New-Object System.Windows.Forms.NotifyIcon
$n.Icon = [System.Drawing.SystemIcons]::Information
$n.Visible = $true
$n.ShowBalloonTip(5000, 'qr-clip', $env:QRCLIP_MSG, [System.Windows.Forms.ToolTipIcon]::Info)
Start-Sleep -Milliseconds 5500
$n.Dispose()`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", ps)
	cmd.Env = append(cmd.Environ(), "QRCLIP_MSG="+body)
	_ = cmd.Start() // fire and forget
}
