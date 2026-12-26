//go:build !windows

package main

func ensureSingleInstance() bool { return true }
