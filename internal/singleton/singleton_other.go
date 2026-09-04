//go:build !linux

package singleton

func takeOver(name string) func() { return func() {} }
