package kvm

import (
	"encoding/binary"
	"fmt"
	"unsafe"

	"github.com/suman9054/supersand/assets"
)

const (
	bootParams        = 0x10000
	cmdlineAt         = 0x20000
	kernelAt          = 0x100000
	initrdAt          = 128 << 20
	virtioConsoleAddr = 0xd0000000
	virtioConsoleSize = 0x1000
	virtioConsoleIRQ  = 5
	cmdline           = "console=ttyS0 earlyprintk=serial reboot=k panic=1 rdinit=/init\x00"
	cmdwithvirtio     = "console=hvc0 virtio_mmio.device=4K@0xd0000000:5 earlyprintk=serial reboot=k panic=1 rdinit=/init\x00"
)

// it is for 32bit protected mode
func (k *kvm) setTSSaddr() error {

	if _, err := ioctl(uintptr(k.vmfd), KVM_SET_TSS_ADDR, 0xffffd000); err != nil {
		return fmt.Errorf("unable to set TSS address error : %w", err)
	}
	return nil
}

// i have to acll it before setting up vcpus
func (k *kvm) setIdentymap(idmap uint64) error {

	if _, err := ioctl(uintptr(k.vmfd), KVM_SET_IDENTITY_MAP, uintptr(unsafe.Pointer(&idmap))); err != nil {
		return fmt.Errorf("unable to set identity map")
	}
	return nil
}

// i dont know google and every ai says it is abosultly nessagry to boot kurnel.kurnel optimize its internal intrupts using an low frequency clock
func (k *kvm) creatPTI2(pit [64]byte) error {

	if _, err := ioctl(uintptr(k.vmfd), KVM_CREAT_PIT2, uintptr(unsafe.Pointer(&pit[0]))); err != nil {
		return fmt.Errorf("unable to creat PIT2 error : %w", err)
	}
	return nil
}

func (k *kvm) LoadKurnel(memorysize int, rootfs []byte, cmd string) error {
	bz := assets.Akurnel
	memSize := memorysize << 20
	if len(bz) < 0x1000 || string(bz[0x202:0x206]) != "HdrS" {
		return fmt.Errorf("bad kernel image")
	}
	if cmd == "" {
		return fmt.Errorf("kernel cmdline is required")
	}
	if cmd[len(cmd)-1] != 0 {
		cmd += "\x00"
	}
	setup := int(bz[0x1f1])
	if setup == 0 {
		setup = 4
	}
	off := (setup + 1) * 512
	if off >= len(bz) || len(bz)-off > initrdAt-kernelAt || len(rootfs) > memSize-initrdAt {
		return fmt.Errorf("base memory is not enough to load the kurnal and rootfs")
	}
	if err := k.memory.CopyProgramInMemory(kernelAt, bz[off:]); err != nil {
		return fmt.Errorf("failed to loadd the kurnal in memory %w", err)
	}

	if err := k.memory.CopyProgramInMemory(initrdAt, rootfs); err != nil {

		return fmt.Errorf("Failde to load rootfs in memory %w", err)
	}

	if err := k.memory.CopyProgramInMemory(cmdlineAt, []byte(cmd)); err != nil {
		return fmt.Errorf("failed to load cmd at memory error  %w", err)
	}

	bp := k.memory.AcessMemory(bootParams, bootParams+4096)
	copy(bp[0x1f1:0x202+int(bz[0x201])], bz[0x1f1:]) // setup header
	bp[0x210] = 0xff                                 // loader type
	le := binary.LittleEndian
	if len(rootfs) > 0 {
		le.PutUint32(bp[0x218:], initrdAt)
		le.PutUint32(bp[0x21c:], uint32(len(rootfs)))
	}
	le.PutUint32(bp[0x228:], cmdlineAt)

	e820 := func(i int, addr, size uint64) {
		e := bp[0x2d0+i*20:]
		le.PutUint64(e, addr)
		le.PutUint64(e[8:], size)
		le.PutUint32(e[16:], 1)
	}
	e820(0, 0, 0x9fc00)
	e820(1, kernelAt, uint64(memSize-kernelAt))
	bp[0x1e8] = 2
	return nil
}
