package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"qr-clip/internal/wire"
)

type rangeDialogResult struct {
	value     string
	cancelled bool
	err       error
}

// rangeDialog delegates editing, selection, and clipboard handling to GTK.
func rangeDialog(ctx context.Context, initial string) rangeDialogResult {
	message := "Enter ranges (for example 3-9,42). Leave empty to resend all."
	for {
		cmd := exec.CommandContext(ctx, "zenity", "--entry", "--title=Resend ranges", "--text="+message, "--entry-text="+initial, "--width=480")
		out, err := cmd.Output()
		if err != nil {
			var exit *exec.ExitError
			if ctx.Err() == nil && errors.As(err, &exit) && exit.ExitCode() == 1 {
				return rangeDialogResult{cancelled: true}
			}
			return rangeDialogResult{err: fmt.Errorf("range input failed (install zenity): %w", err)}
		}
		initial = strings.TrimSpace(string(out))
		value := initial
		if strings.Contains(value, "-only") {
			value = sanitizeRanges(value)
		}
		if initial == "" || value == "all" || value == "*" {
			return rangeDialogResult{value: value}
		}
		if sel, err := wire.ParseRanges(value); err == nil && len(sel) > 0 {
			return rangeDialogResult{value: value}
		}
		message = "Invalid range. Enter numbers and ranges such as 3-9,42."
	}
}
