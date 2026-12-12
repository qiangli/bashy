// Command pkglist lists the files an .rpm package installs, one absolute path
// per line, like `rpm -qlp FILE`. It reads only the package headers, so the
// release check needs no rpm binary and no package manager (Sprint 227).
package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
)

const (
	tagOldFilenames = 1027
	tagDirIndexes   = 1116
	tagBasenames    = 1117
	tagDirNames     = 1118

	typeInt32       = 4
	typeStringArray = 8
)

var headerMagic = [3]byte{0x8e, 0xad, 0xe8}

type entry struct{ tag, typ, offset, count uint32 }

type header struct {
	entries []entry
	data    []byte
}

func readHeader(r io.Reader) (header, error) {
	var intro [16]byte
	if _, err := io.ReadFull(r, intro[:]); err != nil {
		return header{}, fmt.Errorf("read header intro: %w", err)
	}
	if [3]byte(intro[:3]) != headerMagic {
		return header{}, errors.New("not an rpm header (bad magic)")
	}
	n := binary.BigEndian.Uint32(intro[8:12])
	size := binary.BigEndian.Uint32(intro[12:16])
	if n > 1<<16 || size > 1<<28 {
		return header{}, fmt.Errorf("implausible rpm header: %d entries, %d bytes", n, size)
	}
	h := header{entries: make([]entry, n), data: make([]byte, size)}
	for i := range h.entries {
		var b [16]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return header{}, fmt.Errorf("read header entry: %w", err)
		}
		h.entries[i] = entry{binary.BigEndian.Uint32(b[0:4]), binary.BigEndian.Uint32(b[4:8]), binary.BigEndian.Uint32(b[8:12]), binary.BigEndian.Uint32(b[12:16])}
	}
	if _, err := io.ReadFull(r, h.data); err != nil {
		return header{}, fmt.Errorf("read header data: %w", err)
	}
	return h, nil
}

func (h header) find(tag uint32) (entry, bool) {
	for _, e := range h.entries {
		if e.tag == tag {
			return e, true
		}
	}
	return entry{}, false
}

func (h header) strings(tag uint32) ([]string, error) {
	e, ok := h.find(tag)
	if !ok {
		return nil, nil
	}
	if e.typ != typeStringArray {
		return nil, fmt.Errorf("tag %d: type %d, want string array", tag, e.typ)
	}
	out := make([]string, 0, e.count)
	p := int(e.offset)
	for i := uint32(0); i < e.count; i++ {
		end := p
		for end < len(h.data) && h.data[end] != 0 {
			end++
		}
		if end >= len(h.data) {
			return nil, fmt.Errorf("tag %d: string runs past the header", tag)
		}
		out = append(out, string(h.data[p:end]))
		p = end + 1
	}
	return out, nil
}

func (h header) int32s(tag uint32) ([]uint32, error) {
	e, ok := h.find(tag)
	if !ok {
		return nil, nil
	}
	if e.typ != typeInt32 {
		return nil, fmt.Errorf("tag %d: type %d, want int32", tag, e.typ)
	}
	end := int(e.offset) + 4*int(e.count)
	if end > len(h.data) {
		return nil, fmt.Errorf("tag %d: array runs past the header", tag)
	}
	out := make([]uint32, e.count)
	for i := range out {
		out[i] = binary.BigEndian.Uint32(h.data[int(e.offset)+4*i:])
	}
	return out, nil
}

// List returns the installed paths of the rpm read from r.
func List(r io.Reader) ([]string, error) {
	var lead [96]byte
	if _, err := io.ReadFull(r, lead[:]); err != nil {
		return nil, fmt.Errorf("read rpm lead: %w", err)
	}
	if lead[0] != 0xed || lead[1] != 0xab || lead[2] != 0xee || lead[3] != 0xdb {
		return nil, errors.New("not an rpm package (bad lead magic)")
	}
	sig, err := readHeader(r)
	if err != nil {
		return nil, fmt.Errorf("signature: %w", err)
	}
	// The signature header is padded to an 8-byte boundary.
	if pad := (8 - (16+16*len(sig.entries)+len(sig.data))%8) % 8; pad > 0 {
		if _, err := io.CopyN(io.Discard, r, int64(pad)); err != nil {
			return nil, fmt.Errorf("signature padding: %w", err)
		}
	}
	h, err := readHeader(r)
	if err != nil {
		return nil, fmt.Errorf("main header: %w", err)
	}
	if old, err := h.strings(tagOldFilenames); err != nil || len(old) > 0 {
		return old, err
	}
	base, err := h.strings(tagBasenames)
	if err != nil {
		return nil, err
	}
	dirs, err := h.strings(tagDirNames)
	if err != nil {
		return nil, err
	}
	idx, err := h.int32s(tagDirIndexes)
	if err != nil {
		return nil, err
	}
	if len(idx) != len(base) {
		return nil, fmt.Errorf("%d basenames but %d directory indexes", len(base), len(idx))
	}
	out := make([]string, len(base))
	for i, b := range base {
		if int(idx[i]) >= len(dirs) {
			return nil, fmt.Errorf("directory index %d out of range", idx[i])
		}
		out[i] = dirs[idx[i]] + b
	}
	return out, nil
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: pkglist FILE.rpm   (lists installed paths, like rpm -qlp)")
		os.Exit(2)
	}
	f, err := os.Open(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "pkglist:", err)
		os.Exit(1)
	}
	defer f.Close()
	paths, err := List(bufio.NewReader(f))
	if err != nil {
		fmt.Fprintf(os.Stderr, "pkglist: %s: %v\n", os.Args[1], err)
		os.Exit(1)
	}
	w := bufio.NewWriter(os.Stdout)
	for _, p := range paths {
		fmt.Fprintln(w, p)
	}
	w.Flush()
}
