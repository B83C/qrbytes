package wire

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// FormatRanges turns a set of indices into the shortest comma-separated run
// list, e.g. [3 4 5 6 42 55 56] -> "3-6,42,55-56". Empty input -> "".
func FormatRanges(idx []int) string {
	if len(idx) == 0 {
		return ""
	}
	s := append([]int(nil), idx...)
	sort.Ints(s)

	var b strings.Builder
	for i := 0; i < len(s); {
		j := i
		for j+1 < len(s) && s[j+1] == s[j]+1 {
			j++
		}
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		if i == j {
			b.WriteString(strconv.Itoa(s[i]))
		} else {
			fmt.Fprintf(&b, "%d-%d", s[i], s[j])
		}
		i = j + 1
	}
	return b.String()
}

// ParseRanges parses "3-6,42,55-56" (whitespace ok) into a sorted, de-duped
// slice of indices. An empty string yields nil, nil.
func ParseRanges(s string) ([]int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	seen := map[int]bool{}
	var out []int
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		lo, hi, err := parsePart(part)
		if err != nil {
			return nil, err
		}
		for v := lo; v <= hi; v++ {
			if !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	sort.Ints(out)
	return out, nil
}

func parsePart(part string) (lo, hi int, err error) {
	if dash := strings.IndexByte(part, '-'); dash > 0 {
		lo, err = strconv.Atoi(strings.TrimSpace(part[:dash]))
		if err != nil {
			return 0, 0, fmt.Errorf("bad range %q", part)
		}
		hi, err = strconv.Atoi(strings.TrimSpace(part[dash+1:]))
		if err != nil {
			return 0, 0, fmt.Errorf("bad range %q", part)
		}
		if hi < lo {
			lo, hi = hi, lo
		}
		return lo, hi, nil
	}
	v, err := strconv.Atoi(part)
	if err != nil {
		return 0, 0, fmt.Errorf("bad index %q", part)
	}
	return v, v, nil
}
