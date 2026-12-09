//go:build !linux

package main

func runPayload(self string, offset, size int64) {
	runCached(self, offset, size)
}
