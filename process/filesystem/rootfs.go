package rootfs

import (
	"bytes"
	"fmt"
)

// Rootfs builds an initramfs (cpio "newc" format) in memory.
type Rootfs struct {
	buf bytes.Buffer
	ino int
}

func (r *Rootfs) entry(name string, mode, major, minor int, data []byte) {
	r.ino++
	fmt.Fprintf(&r.buf, "070701%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X",
		r.ino, mode, 0, 0, 1, 0, len(data), 0, 0, major, minor, len(name)+1, 0)
	r.buf.WriteString(name)
	r.buf.WriteByte(0)
	r.pad()
	r.buf.Write(data)
	r.pad()
}

func (r *Rootfs) pad() {
	for r.buf.Len()%4 != 0 {
		r.buf.WriteByte(0)
	}
}

// Names have no leading slash. Add a directory before the files in it.
func (r *Rootfs) Dir(name string)               { r.entry(name, 0o040755, 0, 0, nil) }
func (r *Rootfs) File(name string, data []byte) { r.entry(name, 0o100755, 0, 0, data) }
func (r *Rootfs) CharDev(name string, major, minor int) {
	r.entry(name, 0o020600, major, minor, nil)
}

// Bytes finishes the archive. Call it once.
func (r *Rootfs) Bytes() []byte {
	r.entry("TRAILER!!!", 0, 0, 0, nil)
	return r.buf.Bytes()
}

// BuildRootfs makes a minimal rootfs with your program as /init.
func BuildRootfs(initBin []byte) []byte {
	var r Rootfs
	r.Dir("dev")
	r.Dir("dev/pts")
	r.CharDev("dev/console", 5, 1) // no sudo or mknod needed
	r.CharDev("dev/null", 1, 3)
	r.CharDev("dev/zero", 1, 5)
	r.CharDev("dev/urandom", 1, 9)
	r.CharDev("dev/kmsg", 1, 11)
	r.CharDev("dev/hvc0", 229, 0)
	r.Dir("proc")
	r.Dir("sys")
	r.Dir("tmp")
	r.Dir("data") // mount point for your file share
	r.File("init", initBin)
	return r.Bytes()
}
