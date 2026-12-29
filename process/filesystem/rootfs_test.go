package rootfs

import (
	"bytes"
	"strconv"
	"testing"
)

type cpioEntry struct {
	name  string
	mode  uint64
	major uint64
	minor uint64
	data  []byte
}

func parseCPIO(t *testing.T, archive []byte) []cpioEntry {
	t.Helper()
	var entries []cpioEntry
	off := 0
	for off < len(archive) {
		if off+110 > len(archive) {
			t.Fatalf("truncated cpio header at offset %d", off)
		}
		hdr := string(archive[off : off+110])
		if hdr[:6] != "070701" {
			t.Fatalf("bad cpio magic %q at offset %d", hdr[:6], off)
		}
		parseHex := func(start, end int) uint64 {
			v, err := strconv.ParseUint(hdr[start:end], 16, 64)
			if err != nil {
				t.Fatalf("bad hex field %q: %v", hdr[start:end], err)
			}
			return v
		}
		mode := parseHex(14, 22)
		filesize := int(parseHex(54, 62))
		rmajor := parseHex(78, 86)
		rminor := parseHex(86, 94)
		namesize := int(parseHex(94, 102))
		off += 110

		if namesize == 0 || off+namesize > len(archive) {
			t.Fatalf("invalid namesize %d at offset %d", namesize, off)
		}
		name := string(archive[off : off+namesize-1])
		off += namesize
		off = (off + 3) &^ 3

		if off+filesize > len(archive) {
			t.Fatalf("truncated data for %q at offset %d", name, off)
		}
		data := archive[off : off+filesize]
		off += filesize
		off = (off + 3) &^ 3

		if name == "TRAILER!!!" {
			break
		}
		entries = append(entries, cpioEntry{
			name:  name,
			mode:  mode,
			major: rmajor,
			minor: rminor,
			data:  data,
		})
	}
	return entries
}

func TestBuildRootfsEntries(t *testing.T) {
	initData := []byte("fake-init")
	entries := parseCPIO(t, BuildRootfs(initData))

	byName := make(map[string]cpioEntry, len(entries))
	order := make(map[string]int, len(entries))
	for i, e := range entries {
		byName[e.name] = e
		order[e.name] = i
	}

	dirs := []string{"dev", "dev/pts", "proc", "sys", "tmp", "data"}
	for _, d := range dirs {
		e, ok := byName[d]
		if !ok {
			t.Fatalf("missing directory %q", d)
		}
		if e.mode != 0o040755 {
			t.Fatalf("dir %q mode = %#o, want 040755", d, e.mode)
		}
	}

	devs := []struct {
		name  string
		major uint64
		minor uint64
	}{
		{"dev/console", 5, 1},
		{"dev/null", 1, 3},
		{"dev/zero", 1, 5},
		{"dev/urandom", 1, 9},
		{"dev/kmsg", 1, 11},
		{"dev/hvc0", 229, 0},
	}
	for _, d := range devs {
		e, ok := byName[d.name]
		if !ok {
			t.Fatalf("missing char device %q", d.name)
		}
		if e.mode != 0o020600 {
			t.Fatalf("device %q mode = %#o, want 020600", d.name, e.mode)
		}
		if e.major != d.major || e.minor != d.minor {
			t.Fatalf("device %q = (%d,%d), want (%d,%d)", d.name, e.major, e.minor, d.major, d.minor)
		}
		if order["dev"] >= order[d.name] {
			t.Fatalf("directory \"dev\" must appear before %q", d.name)
		}
	}
	if order["dev"] >= order["dev/pts"] {
		t.Fatal("directory \"dev\" must appear before \"dev/pts\"")
	}

	initEntry, ok := byName["init"]
	if !ok {
		t.Fatal("missing \"init\" file")
	}
	if initEntry.mode != 0o100755 {
		t.Fatalf("init mode = %#o, want 0100755", initEntry.mode)
	}
	if !bytes.Equal(initEntry.data, initData) {
		t.Fatalf("init data = %q, want %q", initEntry.data, initData)
	}
}
