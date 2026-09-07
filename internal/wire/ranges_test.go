package wire

import (
	"reflect"
	"testing"
)

func TestRangesRoundTrip(t *testing.T) {
	cases := []struct {
		in  []int
		str string
	}{
		{nil, ""},
		{[]int{5}, "5"},
		{[]int{3, 4, 5, 6}, "3-6"},
		{[]int{3, 4, 5, 6, 42, 55, 56}, "3-6,42,55-56"},
		{[]int{56, 3, 55, 5, 6, 42, 4}, "3-6,42,55-56"}, // unsorted in
	}
	for _, c := range cases {
		got := FormatRanges(c.in)
		if got != c.str {
			t.Fatalf("Format(%v) = %q, want %q", c.in, got, c.str)
		}
		back, err := ParseRanges(got)
		if err != nil {
			t.Fatal(err)
		}
		want := c.in
		if want == nil {
			if back != nil {
				t.Fatalf("Parse(%q) = %v, want nil", got, back)
			}
			continue
		}
		norm := FormatRanges(want)
		if FormatRanges(back) != norm {
			t.Fatalf("Parse(%q) = %v (%q), want %q", got, back, FormatRanges(back), norm)
		}
	}
}

func TestParseRangesForgiving(t *testing.T) {
	got, err := ParseRanges(" 1, 3-5 , 5 , 9-7 ")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []int{1, 3, 4, 5, 7, 8, 9}) {
		t.Fatalf("got %v", got)
	}
	if _, err := ParseRanges("1,x,3"); err == nil {
		t.Fatal("expected error on bad token")
	}
}
