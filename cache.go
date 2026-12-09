//go:build !linux

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// runPayload extracts the embedded executable into a cache directory (once per
// build), then runs it with the same arguments and standard streams.
func runPayload(self string, offset, size int64) {
	f, err := os.Open(self)
	if err != nil {
		fatal("cannot open %s: %v", self, err)
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		fatal("cannot stat %s: %v", self, err)
	}
	// The payload size and mtime identify this exact packed build.
	cacheDir := filepath.Join(os.TempDir(), fmt.Sprintf(".zstdexe-%d-%d", size, st.ModTime().UnixNano()))
	binPath := filepath.Join(cacheDir, filepath.Base(self))

	if _, err := os.Stat(binPath); err != nil {
		if err := extract(f, offset, size, filepath.Dir(self), cacheDir, binPath); err != nil {
			// Another process may have finished extracting the same build first.
			if _, statErr := os.Stat(binPath); statErr != nil {
				fatal("extraction failed: %v", err)
			}
		}
	}

	// os/exec is used because syscall.Exec is not supported on Windows.
	cmd := &exec.Cmd{
		Path:   binPath,
		Args:   os.Args,
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	}
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			os.Exit(exitErr.ExitCode())
		}
		fatal("cannot run %s: %v", binPath, err)
	}
}

// extract writes the decompressed payload to binPath. The files next to the
// packed executable are symlinked into cacheDir so bundled resources still resolve.
func extract(f *os.File, offset, size int64, origDir, cacheDir, binPath string) error {
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		return err
	}
	linkSiblings(origDir, cacheDir, filepath.Base(binPath))

	return writeFileAtomic(binPath, func(out *os.File) error {
		return copyPayload(out, f, offset, size, "extracting")
	})
}

// linkSiblings symlinks the other files in origDir into cacheDir. Failures, such
// as missing symlink privilege on Windows, are ignored.
func linkSiblings(origDir, cacheDir, binName string) {
	entries, _ := os.ReadDir(origDir)
	for _, e := range entries {
		if e.Name() != binName {
			_ = os.Symlink(filepath.Join(origDir, e.Name()), filepath.Join(cacheDir, e.Name()))
		}
	}
}
