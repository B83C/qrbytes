//go:build !linux

package main

func relaunchInTerminal() bool { return false }
func restartSelf()             {}
func showText(text string)     {}
