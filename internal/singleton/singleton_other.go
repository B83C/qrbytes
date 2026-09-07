//go:build !linux && !windows

package singleton

func takeOver(name string) func() { return func() {} }
