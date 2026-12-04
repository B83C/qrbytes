package qrterm

import (
	"bytes"
	"image/gif"
	"testing"
)

func TestProbeRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteProbe(&buf); err != nil {
		t.Fatal(err)
	}
	g, err := gif.DecodeAll(&buf)
	if err != nil {
		t.Fatal(err)
	}
	for f, img := range g.Image {
		res, seen := ReadProbe(img)
		if !seen {
			t.Fatalf("frame %d: probe not found", f)
		}
		for _, r := range res {
			if r.Mono != 1 || r.RGB != 3 {
				t.Errorf("frame %d scale %d: mono %d/1 rgb %d/3", f, r.Scale, r.Mono, r.RGB)
			}
		}
	}
}
