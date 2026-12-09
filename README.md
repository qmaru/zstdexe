# zstdexe

zstdexe packs an executable into a zstd-compressed, self-extracting binary, similar to UPX.

## Install

```sh
go install github.com/qmaru/zstdexe@latest
```

Or from a checkout: `go install .`

## Usage

```sh
zstdexe app       # pack in place
zstdexe -d app    # restore in place
```

On Linux, packed programs run from memory (memfd) by default. That mode has no filesystem path for the program, so anything that re-runs `/proc/self/exe` (for example, to spawn a background child process) fails with `ENOENT`. Set `ZSTDEXE_MEMFD=0` to run from a cache in the temp directory instead. Other systems always use the cache. Packing and restoring show a progress bar on a terminal.