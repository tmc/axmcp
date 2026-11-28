//go:build !darwin || !cgo

package main

func installAtexitHandler() {}

func setDiagFd(int) {}
