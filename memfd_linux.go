package main

import (
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// runPayload decompresses the embedded executable into an anonymous memory file
// and replaces this process with it, so nothing is written to disk. The payload
// has no filesystem path, so programs that re-run /proc/self/exe will fail; set
// ZSTDEXE_MEMFD=0 to use the cache directory instead.
func runPayload(self string, offset, size int64) {
	if os.Getenv("ZSTDEXE_MEMFD") == "0" {
		runCached(self, offset, size)
		return
	}

	f, err := os.Open(self)
	if err != nil {
		fatal("cannot open %s: %v", self, err)
	}
	defer f.Close()

	fd, err := unix.MemfdCreate("zstdexe", 0)
	if err != nil {
		fatal("memfd_create failed: %v", err)
	}

	w := os.NewFile(uintptr(fd), "zstdexe")
	if err := copyPayload(w, f, offset, size, ""); err != nil {
		w.Close()
		fatal("extraction failed: %v", err)
	}
	// Executing a file that is open for writing fails with ETXTBSY, so reopen it read-only.
	ro, err := os.Open(fmt.Sprintf("/proc/self/fd/%d", fd))
	w.Close()
	if err != nil {
		fatal("cannot reopen payload: %v", err)
	}

	err = syscall.Exec(fmt.Sprintf("/proc/self/fd/%d", ro.Fd()), os.Args, os.Environ())
	fatal("cannot run payload: %v", err)
}
