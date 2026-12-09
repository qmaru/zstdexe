// zstdexe turns an executable into a zstd-compressed, self-extracting binary,
// similar in spirit to UPX.
//
// A packed file is a copy of this program, followed by the zstd-compressed
// original executable and a 16-byte footer (little-endian payload length and
// magic). At startup the program looks for the footer: if present it runs the
// payload (from memory on Linux, from a cache directory elsewhere); otherwise it
// acts as the packer command line.
package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
)

const (
	magic      = "ZSTDEXE1"
	footerSize = 16 // 8-byte payload length + 8-byte magic
)

func main() {
	self, err := os.Executable()
	if err != nil {
		fatal("cannot locate executable: %v", err)
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}

	if offset, size, ok := readFooter(self); ok {
		runPayload(self, offset, size)
		return
	}
	runPacker(self)
}

// readFooter returns the offset and size of the compressed payload if path ends
// with a valid footer.
func readFooter(path string) (offset, size int64, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil || st.Size() <= footerSize {
		return 0, 0, false
	}

	var footer [footerSize]byte
	if _, err := f.ReadAt(footer[:], st.Size()-footerSize); err != nil || string(footer[8:]) != magic {
		return 0, 0, false
	}

	size = int64(binary.LittleEndian.Uint64(footer[:8]))
	offset = st.Size() - footerSize - size
	if size <= 0 || offset <= 0 {
		return 0, 0, false
	}
	return offset, size, true
}

// copyPayload decompresses the zstd payload at [offset, offset+size) of src into out.
// An empty label disables the progress bar.
func copyPayload(out io.Writer, src *os.File, offset, size int64, label string) error {
	zr, err := zstd.NewReader(withProgress(io.NewSectionReader(src, offset, size), label, size))
	if err != nil {
		return err
	}
	defer zr.Close()

	_, err = io.Copy(out, zr)
	return err
}

// runPacker implements the command line: "zstdexe <file>" packs in place and
// "zstdexe -d <file>" restores the original executable.
func runPacker(self string) {
	args := os.Args[1:]
	switch {
	case len(args) == 1 && args[0] != "-h" && args[0] != "--help":
		if err := packFile(self, args[0]); err != nil {
			fatal("pack failed: %v", err)
		}
	case len(args) == 2 && args[0] == "-d":
		if err := unpackFile(args[1]); err != nil {
			fatal("restore failed: %v", err)
		}
	default:
		fmt.Fprintln(os.Stderr, "usage:\n  zstdexe <file>      pack in place\n  zstdexe -d <file>   restore in place")
		os.Exit(1)
	}
}

// packFile replaces target with a copy of this program, followed by the
// zstd-compressed contents of target and the footer.
func packFile(stubPath, target string) error {
	if _, _, ok := readFooter(target); ok {
		return fmt.Errorf("%s is already packed", target)
	}
	before, err := os.Stat(target)
	if err != nil {
		return err
	}

	err = writeFileAtomic(target, func(out *os.File) error {
		stub, err := os.Open(stubPath)
		if err != nil {
			return err
		}
		defer stub.Close()
		if _, err := io.Copy(out, stub); err != nil {
			return err
		}

		payloadStart, err := out.Seek(0, io.SeekCurrent)
		if err != nil {
			return err
		}
		in, err := os.Open(target)
		if err != nil {
			return err
		}
		defer in.Close()

		zw, err := zstd.NewWriter(out, zstd.WithEncoderLevel(zstd.SpeedBestCompression))
		if err != nil {
			return err
		}
		if _, err := io.Copy(zw, withProgress(in, "packing", before.Size())); err != nil {
			return err
		}
		if err := zw.Close(); err != nil {
			return err
		}

		payloadEnd, err := out.Seek(0, io.SeekCurrent)
		if err != nil {
			return err
		}
		var footer [footerSize]byte
		binary.LittleEndian.PutUint64(footer[:8], uint64(payloadEnd-payloadStart))
		copy(footer[8:], magic)
		_, err = out.Write(footer[:])
		return err
	})
	if err != nil {
		return err
	}

	after, err := os.Stat(target)
	if err != nil {
		return err
	}
	fmt.Printf("packed %s: %.2f MB -> %.2f MB\n", target,
		float64(before.Size())/1024/1024, float64(after.Size())/1024/1024)
	return nil
}

// unpackFile replaces target with its decompressed payload.
func unpackFile(target string) error {
	offset, size, ok := readFooter(target)
	if !ok {
		return fmt.Errorf("%s is not packed", target)
	}

	err := writeFileAtomic(target, func(out *os.File) error {
		in, err := os.Open(target)
		if err != nil {
			return err
		}
		defer in.Close()
		return copyPayload(out, in, offset, size, "restoring")
	})
	if err != nil {
		return err
	}

	fmt.Printf("restored %s\n", target)
	return nil
}

// writeFileAtomic creates a temporary file next to path, fills it with write,
// makes it executable and renames it over path. The file is closed before the
// rename, which Windows requires.
func writeFileAtomic(path string, write func(out *os.File) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".zstdexe-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename

	if err := write(tmp); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0755); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// withProgress wraps r with a progress bar on stderr. The bar is only drawn when
// stderr is a terminal, so piped output stays clean.
func withProgress(r io.Reader, label string, total int64) io.Reader {
	if label == "" {
		return r
	}
	fi, err := os.Stderr.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return r
	}
	return &progressReader{r: r, label: label, total: total}
}

// progressReader redraws a fixed-width bar on stderr as data is read through it.
type progressReader struct {
	r     io.Reader
	label string
	total int64
	done  int64
	last  time.Time
}

const barWidth = 30

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.done += int64(n)
	finished := err != nil
	if finished || time.Since(p.last) >= 100*time.Millisecond {
		p.last = time.Now()
		p.draw(finished)
	}
	return n, err
}

func (p *progressReader) draw(finished bool) {
	pct := 100.0
	if p.total > 0 {
		pct = min(float64(p.done)*100/float64(p.total), 100)
	}
	filled := int(pct * barWidth / 100)
	fmt.Fprintf(os.Stderr, "\r%-10s [%s%s] %3.0f%%", p.label,
		strings.Repeat("#", filled), strings.Repeat("-", barWidth-filled), pct)
	if finished {
		fmt.Fprintln(os.Stderr)
	}
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "[zstdexe] "+format+"\n", args...)
	os.Exit(1)
}
