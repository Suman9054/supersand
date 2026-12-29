package kvm

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

const (
	kvmRunImmediateExitOff = 1
	kvmRunExitReasonOff    = 8
	kvmRunIODirOff         = 32
	kvmRunIOSizeOff        = 33
	kvmRunIOPortOff        = 34
	kvmRunIOCountOff       = 36
	kvmRunIODataOff        = 40
	kvmRunMMIOAddrOff      = 32
	kvmRunMMIODataOff      = 40
	kvmRunMMIOLenOff       = 48
	kvmRunMMIOWriteOff     = 52
	kvmRunMinSize          = 56

	kvmExitIOIn  = 0
	kvmExitIOOut = 1

	com1DataPort = 0x3f8
	com1IIRPort  = 0x3fa
	com1LCRPort  = 0x3fb
	com1LSRPort  = 0x3fd
	com1LSRReady = 0x60
	com1NoIRQ    = 0x01

	i8042CmdPort = 0x64
	i8042Reset   = 0xfe

	maxTraced = 70
)

var errGuestReset = errors.New("kvm: guest requested reset")

// MMIOHandler handles a KVM_EXIT_MMIO exit.
// When isWrite is true, data holds the bytes written by the guest.
// When isWrite is false, the handler fills data with the bytes to return.
type MMIOHandler func(physAddr uint64, data []byte, isWrite bool)

func (k *kvm) validateCanStart() error {
	if k.vmfd <= 0 {
		return errors.New("kvm: VM is not created")
	}
	if len(k.vcpus) == 0 {
		return errors.New("kvm: no vCPU created")
	}
	if !k.running.CompareAndSwap(false, true) {
		return errors.New("kvm: VM is already running")
	}
	return nil
}

func (k *kvm) runFromStart() error {
	if err := k.validateCanStart(); err != nil {
		return err
	}
	defer k.running.Store(false)
	k.stopped.Store(false)
	return k.runLoop(0, k.mmio)
}

func (k *kvm) signalStop() {
	k.stopped.Store(true)
	for i := range k.vcpus {
		if len(k.vcpus[i].run) > kvmRunImmediateExitOff {
			k.vcpus[i].run[kvmRunImmediateExitOff] = 1
		}
	}
	if tid := k.vcpuTID.Load(); tid > 0 {
		_ = unix.Tgkill(os.Getpid(), int(tid), unix.SIGURG)
	}
}

// runLoop executes the given vCPU until it halts, stops, resets or hits an unhandled exit.
func (k *kvm) runLoop(vcpuIdx int, mmio MMIOHandler) error {
	if vcpuIdx < 0 || vcpuIdx >= len(k.vcpus) {
		return fmt.Errorf("kvm: invalid vcpu index %d", vcpuIdx)
	}
	v := &k.vcpus[vcpuIdx]
	if len(v.run) < kvmRunMinSize {
		return fmt.Errorf("kvm: kvm_run mmap too small (%d bytes)", len(v.run))
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	k.vcpuTID.Store(int32(unix.Gettid()))
	defer k.vcpuTID.Store(0)
	v.run[kvmRunImmediateExitOff] = 0

	for {
		if k.stopped.Load() {
			return nil
		}
		if _, err := ioctl(uintptr(v.vcpufd), KVM_RUN, 0); err != nil {
			if errors.Is(err, unix.EINTR) {
				if k.stopped.Load() {
					return nil
				}
				continue
			}
			return fmt.Errorf("kvm: KVM_RUN failed: %w", err)
		}
		done, err := k.handelKvmExits(v.run, mmio)
		if err != nil {
			return fmt.Errorf("unable to handele kvm exit error : %w", err)
		}
		if done {
			return nil
		}
	}
}

func (k *kvm) handelKvmExits(run []byte, mmio MMIOHandler) (bool, error) {
	le := binary.LittleEndian

	switch exitReason := le.Uint32(run[kvmRunExitReasonOff:]); exitReason {
	case KVM_EXIT_IO:
		err := k.handleIO(run)
		if errors.Is(err, errGuestReset) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
	case KVM_EXIT_HLT:
		return true, nil
	case KVM_EXIT_MMIO:
		physAddr := le.Uint64(run[kvmRunMMIOAddrOff:])
		if mmio == nil {
			return false, fmt.Errorf("kvm: unhandled MMIO exit at %#x", physAddr)
		}
		length := le.Uint32(run[kvmRunMMIOLenOff:])
		if length > 8 {
			return false, fmt.Errorf("kvm: invalid MMIO length %d", length)
		}
		isWrite := run[kvmRunMMIOWriteOff] != 0
		mmio(physAddr, run[kvmRunMMIODataOff:kvmRunMMIODataOff+length], isWrite)
	case KVM_EXIT_SHUTDOWN:
		return false, errors.New("kvm: guest triple fault / shutdown")
	case KVM_EXIT_FAIL_ENTRY:
		return false, fmt.Errorf("kvm: entry failure (hardware_entry_failure_reason=%#x)", le.Uint64(run[32:]))
	case KVM_EXIT_INTERNAL_ERROR:
		return false, fmt.Errorf("kvm: internal error (suberror=%d)", le.Uint32(run[32:]))
	default:
		return false, fmt.Errorf("kvm: unhandled exit reason %d", exitReason)
	}
	return false, nil
}

// handleIO emulates just enough of COM1 to show guest boot logs.
func (k *kvm) handleIO(run []byte) error {
	if len(run) < kvmRunMinSize {
		return fmt.Errorf("kvm: kvm_run mmap too small (%d bytes)", len(run))
	}
	le := binary.LittleEndian
	dir := run[kvmRunIODirOff]
	size := int(run[kvmRunIOSizeOff])
	port := le.Uint16(run[kvmRunIOPortOff:])
	count := int(le.Uint32(run[kvmRunIOCountOff:]))
	dataOff := le.Uint64(run[kvmRunIODataOff:])

	total := uint64(size) * uint64(count)
	if dataOff > uint64(len(run)) || total > uint64(len(run))-dataOff {
		return fmt.Errorf("kvm: KVM_EXIT_IO data out of bounds (off=%#x len=%d)", dataOff, total)
	}
	if total == 0 {
		return nil
	}
	data := run[dataOff : dataOff+total]

	if dir == kvmExitIOOut && k.traced < maxTraced {
		k.traced++
		log.Printf("out port=%#x data=%x", port, data)
	}

	switch dir {
	case kvmExitIOOut:
		switch port {
		case com1DataPort:
			if k.com1LCR&0x80 != 0 { // divisor latch, not output
				return nil
			}
			out := k.serial
			if out == nil {
				out = os.Stdout
			}
			if _, err := out.Write(data); err != nil {
				return fmt.Errorf("kvm: serial write: %w", err)
			}
		case com1LCRPort:
			k.com1LCR = data[len(data)-1]
		case i8042CmdPort:
			if data[0] == i8042Reset { // reboot=k
				return errGuestReset
			}
		}
	case kvmExitIOIn:
		clear(data)
		var val byte
		switch port {
		case com1LSRPort:
			val = com1LSRReady
		case com1IIRPort:
			val = com1NoIRQ
		}
		for i := 0; i < count; i++ {
			data[i*size] = val
		}
	}
	return nil
}
