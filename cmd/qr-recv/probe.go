package main

import (
	"context"
	"fmt"
	"time"

	"qr-clip/internal/qrterm"
	"qr-clip/internal/screencap"
)

const probeGrabs = 5

// runProbe screenshots the link probe (qr-send -probe) several times and
// prints how often each module size was readable.
func runProbe(ctx context.Context, outputs []string) error {
	if len(outputs) == 0 {
		outputs = screencap.Outputs(ctx)
	}
	mono := make([]int, len(qrterm.ProbeScales))
	rgb := make([]int, len(qrterm.ProbeScales))
	read := 0
	for attempt := 0; read < probeGrabs && attempt < 3*probeGrabs; attempt++ {
		for _, out := range outputs {
			img, err := screencap.Grab(ctx, out)
			if err != nil {
				return err
			}
			res, seen := qrterm.ReadProbe(img)
			if !seen {
				continue
			}
			for i, r := range res {
				mono[i] += r.Mono
				rgb[i] += r.RGB
			}
			read++
			fmt.Printf("grab %d/%d\n", read, probeGrabs)
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(700 * time.Millisecond):
		}
	}
	if read == 0 {
		return fmt.Errorf("no probe code readable on screen")
	}
	fmt.Println("px/module   mono read   colour read")
	for i, sc := range qrterm.ProbeScales {
		fmt.Printf("%9d   %8d%%   %10d%%\n", sc, mono[i]*100/read, rgb[i]*100/(3*read))
	}
	return nil
}
