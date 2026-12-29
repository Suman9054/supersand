package kvm

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync/atomic"

	"github.com/google/uuid"
	"golang.org/x/sys/unix"
)

// lets move to kvm based containerization with samll footprint and better performance

type kvm struct {
	id         uuid.UUID
	kvmfd      int
	vmfd       int
	vcpus      []vcpu
	memory     kvmbaseMemory
	serial     io.Writer
	com1LCR    uint8
	traced     int
	mmio       MMIOHandler
	hasIRQChip bool
	running    atomic.Bool
	stopped    atomic.Bool
	vcpuTID    atomic.Int32
}

// KVMSnapshot holds the VM state needed to restore a KVM instance.
type KVMSnapshot struct {
	MemorySizeMB int
	Memory       []byte
	Regs         []kvm_regs
	Sregs        []kvm_sregs
	Clock        kvm_clock_data
	HasIRQChip   bool
	IRQChip      kvm_irq_chip
}

type KVM interface {
	CreateVM() error
	Run() error
	Stop() error
	Resume() error
	Snapshot() (*KVMSnapshot, error)
	RestoreKVM(snap *KVMSnapshot) error
	Close() error
}

func NewKVM() (KVM, error) {
	fd, err := unix.Open("/dev/kvm", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("failed to open /dev/kvm: %w", err)
	}
	return &kvm{kvmfd: fd}, nil
}

func (k *kvm) CreateVM() error {
	vmFd, err := ioctl(uintptr(k.kvmfd), KVM_CREATE_VM, 0)
	if err != nil {
		return fmt.Errorf("failed to create VM: %w", err)
	}
	k.vmfd = int(vmFd)
	k.id = uuid.New()
	slog.Info("VM created successfully", "vmFd", vmFd)
	return nil
}

// Run starts executing the VM until it halts, stops, resets, or errors.
func (k *kvm) Run() error {
	return k.runFromStart()
}

// Stop signals the running vCPU loop to exit cleanly.
func (k *kvm) Stop() error {
	if k.vmfd <= 0 {
		return errors.New("kvm: VM is not created")
	}
	k.signalStop()
	return nil
}

// Resume continues executing a stopped VM from its current vCPU state.
func (k *kvm) Resume() error {
	return k.runFromStart()
}

// Snapshot captures guest memory, vCPU registers, clock, and IRQ chip state.
func (k *kvm) Snapshot() (*KVMSnapshot, error) {
	if k.vmfd <= 0 {
		return nil, errors.New("kvm: VM is not created")
	}
	memSizeMB, memCopy, err := k.memory.snapshotMemory()
	if err != nil {
		return nil, err
	}
	regs, sregs, err := k.snapshotVCPUs()
	if err != nil {
		return nil, err
	}
	clock, err := k.snapshotClock()
	if err != nil {
		return nil, err
	}
	irqChip, hasIRQChip, err := k.snapshotIRQChip()
	if err != nil {
		return nil, err
	}
	return &KVMSnapshot{
		MemorySizeMB: memSizeMB,
		Memory:       memCopy,
		Regs:         regs,
		Sregs:        sregs,
		Clock:        clock,
		HasIRQChip:   hasIRQChip,
		IRQChip:      irqChip,
	}, nil
}

// RestoreKVM rebuilds VM memory, IRQ chip, vCPU registers, and clock from snap.
func (k *kvm) RestoreKVM(snap *KVMSnapshot) error {
	if err := validateSnapshot(snap); err != nil {
		return err
	}
	if k.running.Load() {
		return errors.New("kvm: cannot restore while VM is running")
	}
	if k.vmfd <= 0 {
		if err := k.CreateVM(); err != nil {
			return err
		}
	}
	k.releaseVMResources()
	if err := k.restoreMemory(snap); err != nil {
		return err
	}
	if err := k.restoreIRQChip(snap); err != nil {
		return err
	}
	if err := k.restoreVCPUs(snap); err != nil {
		return err
	}
	return k.restoreClock(snap)
}

func validateSnapshot(snap *KVMSnapshot) error {
	if snap == nil {
		return errors.New("kvm: snapshot is nil")
	}
	if snap.MemorySizeMB <= 0 {
		return fmt.Errorf("kvm: invalid snapshot memory size %d MB", snap.MemorySizeMB)
	}
	wantBytes := snap.MemorySizeMB << 20
	if len(snap.Memory) != wantBytes {
		return fmt.Errorf("kvm: snapshot memory length %d does not match %d bytes", len(snap.Memory), wantBytes)
	}
	if len(snap.Regs) == 0 {
		return errors.New("kvm: snapshot has no vCPU regs")
	}
	if len(snap.Regs) != len(snap.Sregs) {
		return fmt.Errorf("kvm: snapshot regs count %d does not match sregs count %d", len(snap.Regs), len(snap.Sregs))
	}
	return nil
}

func (k *kvm) releaseVMResources() {
	k.closevcpu()
	k.memory.freeAllMeomory()
}

func (k *kvm) Close() error {
	k.releaseVMResources()
	if k.vmfd > 0 {
		if err := unix.Close(k.vmfd); err != nil {
			slog.Error("failed to close VM fd", "error", err)
		}
		k.vmfd = 0
	}
	if k.kvmfd > 0 {
		if err := unix.Close(k.kvmfd); err != nil {
			return fmt.Errorf("failed to close KVM fd: %w", err)
		}
		k.kvmfd = 0
	}
	k.hasIRQChip = false
	return nil
}
