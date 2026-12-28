package kvm

import (
	"encoding/binary"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/suman9054/supersand/assets"
	"golang.org/x/sys/unix"
)

// lets move to kvm based containerization with samll footprint and better performance

type kvm struct {
	id     uuid.UUID
	kvmfd  int
	vmfd   int
	vcpus  []vcpu
	memory kvmbaseMemory
}

type KVM interface {
	CreateVM() error
	Close() error
	SetupbaseMemory(size int) error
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

func (k *kvm) Close() error {
	k.closevcpu()
	if len(k.memory.raw) > 0 {
		if err := unix.Munmap(k.memory.raw); err != nil {
			slog.Error("failed to unmap guest memory", "error", err)
		}
		k.memory.raw = nil
	}
	if k.memory.memfd > 0 {
		if err := unix.Close(k.memory.memfd); err != nil {
			slog.Error("failed to close guest memfd", "error", err)
		}
		k.memory.memfd = 0
	}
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
	return nil
}
