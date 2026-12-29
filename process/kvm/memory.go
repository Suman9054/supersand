package kvm

import (
	"errors"
	"fmt"
	"log/slog"
	"unsafe"

	"github.com/google/uuid"

	"golang.org/x/sys/unix"
)

// kvm base memory it the base memory block for every kvm size canbe varied based on kvm need at creation time
type kvmbaseMemory struct {
	size          int
	memfd         int
	gestphysaddr  uint64
	userspaceAddr uint64
	raw           []byte
}

// this is structer for memory register in kvm
type UserMemoryRegion struct {
	Slot          uint32
	Flags         uint32
	GuestPhysAddr uint64
	MemorySize    uint64
	UserspaceAddr uint64
}

// this is 2mb thf anonmus mapd memory regions for dynamic memory asingment to kvm
type region struct {
	mem  []byte // 2mb memory
	full []byte // raw byts
}

type memoryPool struct {
	base map[uuid.UUID]*region // it is for memory region search
	free []uuid.UUID           // just stack of memory region id (fifo)
}

func roundup(x, a uint64) uint64 {
	return (x + a - 1) &^ (a - 1)
}

// i need to provide requard ram size in MB
func (k *kvm) SetupbaseMemory(size int) error {
	if size <= 0 {
		return errormem(0, fmt.Errorf("memory size must be > 0 MB, got %d", size))
	}
	byteSize := size * 1024 * 1024
	fd, err := unix.MemfdCreate("kvm base-memory", unix.MFD_CLOEXEC)
	if err != nil {
		return errormem(0, err)
	}
	if err := unix.Ftruncate(fd, int64(byteSize)); err != nil {
		unix.Close(fd)
		return errormem(1, err)
	}

	ram, errmap := unix.Mmap(fd, 0, byteSize, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if errmap != nil {
		unix.Close(fd)
		return errormem(2, errmap)
	}
	uspaddr := uint64(uintptr(unsafe.Pointer(&ram[0])))
	usrmemr := &UserMemoryRegion{
		Slot:          0,
		Flags:         0,
		GuestPhysAddr: 0x0,
		MemorySize:    uint64(byteSize),
		UserspaceAddr: uspaddr,
	}
	if _, errio := ioctl(uintptr(k.vmfd), KVM_SET_USER_MEMORY_REGION, uintptr(unsafe.Pointer(usrmemr))); errio != nil {
		unix.Close(fd)
		unix.Munmap(ram)
		return errormem(3, errio)
	}
	memoryinfo := kvmbaseMemory{
		size:          size,
		memfd:         fd,
		gestphysaddr:  0x0,
		userspaceAddr: uspaddr,
		raw:           ram,
	}
	k.memory = memoryinfo
	return nil
}

func errormem(pos int, err error) error {
	return fmt.Errorf("failed to creat base-memory error no %d error:%w", pos, err)
}

// it copy an program in to raw memory region it start coping the program at given address if it fails it will clean up the hole program
func (m *kvmbaseMemory) CopyProgramInMemory(startaddr uint64, program []byte) error {
	size := uint64(len(m.raw))
	if len(program) > len(m.raw) {
		return fmt.Errorf("program size in moor than base momory")
	}

	if startaddr > size || uint64(len(program)) > size-startaddr {
		return fmt.Errorf("%d bytes at %#x don't fit in %d bytes of guest memory",
			len(program), startaddr, size)
	}
	num := copy(m.raw[startaddr:], program)
	if num != len(program) {
		clear(m.raw[startaddr:num])
		return fmt.Errorf("failed to load full program inside meomory load %d from %d ", num, len(program))
	}
	return nil
}

func (m *kvmbaseMemory) AcessMemory(startaddr, endaddr uint64) []byte {
	return m.raw[startaddr:endaddr]
}

func (m *kvmbaseMemory) freeAllMeomory() {
	if len(m.raw) > 0 {
		if err := unix.Munmap(m.raw); err != nil {
			slog.Error("failed to unmap guest memory", "error", err)
		}
		m.raw = nil
	}
	if m.memfd > 0 {
		if err := unix.Close(m.memfd); err != nil {
			slog.Error("failed to close guest memfd", "error", err)
		}
		m.memfd = 0
	}
	m.size = 0

}

func (m *kvmbaseMemory) snapshotMemory() (int, []byte, error) {
	if m.size <= 0 || len(m.raw) == 0 {
		return 0, nil, errors.New("kvm: base memory is not initialized")
	}
	return m.size, m.raw, nil
}

func (k *kvm) restoreMemory(snap *KVMSnapshot) error {
	if err := k.SetupbaseMemory(snap.MemorySizeMB); err != nil {
		return err
	}
	copy(k.memory.raw, snap.Memory)
	return nil
}

func (m *memoryPool) getfreememory(size int) (*region, error) {
	var def region
	lenth := len(m.free)
	if lenth == 0 {
		return &def, fmt.Errorf("lenth is 0")
	}
	return m.base[m.free[lenth-1]], nil
}

func (m *memoryPool) allocatteMemory() {
	const size = 2 * 1024 * 1024 // 2mb

}
