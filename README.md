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

Linux runs the packed program from memory; other systems cache it in the temp directory. Packing and restoring show a progress bar on a terminal.