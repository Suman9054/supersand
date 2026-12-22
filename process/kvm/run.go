package kvm

import (
	"encoding/binary"
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

const (
	kvmRunExitReasonOff = 8
	kvmRunMMIOAddrOff   = 32
	kvmRunMMIODataOff   = 40
	kvmRunMMIOLenOff    = 48
	kvmRunMMIOWriteOff  = 52
	kvmRunMinSize       = 56
)

// MMIOHandler handles a KVM_EXIT_MMIO exit.
// When isWrite is true, data holds the bytes written by the guest.
// When isWrite is false, the handler fills data with the bytes to return.
type MMIOHandler func(physAddr uint64, data []byte, isWrite bool)

// Run executes the given vCPU in a loop until it halts or hits an unhandled exit.
func (k *kvm) Run(vcpuIdx int, mmio MMIOHandler) error {
	if vcpuIdx < 0 || vcpuIdx >= len(k.vcpus) {
		return fmt.Errorf("kvm: invalid vcpu index %d", vcpuIdx)
	}
	v := &k.vcpus[vcpuIdx]
	if len(v.run) < kvmRunMinSize {
		return fmt.Errorf("kvm: kvm_run mmap too small (%d bytes)", len(v.run))
	}

	for {
		if _, err := ioctl(uintptr(v.vcpufd), KVM_RUN, 0); err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return fmt.Errorf("kvm: KVM_RUN failed: %w", err)
		}

		exitReason := binary.LittleEndian.Uint32(v.run[kvmRunExitReasonOff : kvmRunExitReasonOff+4])
		switch exitReason {
		case KVM_EXIT_HLT:
			return nil
		case KVM_EXIT_MMIO:
			if mmio == nil {
				physAddr := binary.LittleEndian.Uint64(v.run[kvmRunMMIOAddrOff : kvmRunMMIOAddrOff+8])
				return fmt.Errorf("kvm: unhandled MMIO exit at %#x", physAddr)
			}
			physAddr := binary.LittleEndian.Uint64(v.run[kvmRunMMIOAddrOff : kvmRunMMIOAddrOff+8])
			length := binary.LittleEndian.Uint32(v.run[kvmRunMMIOLenOff : kvmRunMMIOLenOff+4])
			if length > 8 {
				return fmt.Errorf("kvm: invalid MMIO length %d", length)
			}
			isWrite := v.run[kvmRunMMIOWriteOff] != 0
			mmio(physAddr, v.run[kvmRunMMIODataOff:kvmRunMMIODataOff+length], isWrite)
		case KVM_EXIT_SHUTDOWN:
			return fmt.Errorf("kvm: guest triple fault / shutdown")
		case KVM_EXIT_FAIL_ENTRY:
			reason := binary.LittleEndian.Uint64(v.run[32:40])
			return fmt.Errorf("kvm: entry failure (hardware_entry_failure_reason=%#x)", reason)
		case KVM_EXIT_INTERNAL_ERROR:
			suberror := binary.LittleEndian.Uint32(v.run[32:36])
			return fmt.Errorf("kvm: internal error (suberror=%d)", suberror)
		default:
			return fmt.Errorf("kvm: unhandled exit reason %d", exitReason)
		}
	}
}
