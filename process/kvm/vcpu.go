package kvm

import (
	"errors"
	"fmt"
	"log/slog"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	max_etry_size = 256
)

type vcpu struct {
	vcpufd int
	run    []byte
}

type kvm_cpuid2 struct {
	net     uint32
	padding uint32
	entries [max_etry_size]kvm_cpuid_entry2
}

type kvm_cpuid_entry2 struct {
	function uint32
	index    uint32
	flags    uint32
	eax      uint32
	ebx      uint32
	ecx      uint32
	edx      uint32
	padding  [3]uint32
}

func (k *kvm) getsuportedcpuid() (kvm_cpuid2, error) {
	var defval kvm_cpuid2
	c := &kvm_cpuid2{net: max_etry_size}
	x, err := ioctl(uintptr(k.kvmfd), KVM_GET_SUPPORTED_CPUID, uintptr(unsafe.Pointer(c)))
	if err != nil {
		return defval, fmt.Errorf("i dont why this happed error %v", err)
	}

	fmt.Printf("this the value for x %#x\n", x)
	fmt.Printf("Total CPUID entries: %d\n", c.net)

	for i := uint32(0); i < c.net; i++ {
		entry := c.entries[i]

		fmt.Printf(
			"Function: %#x EAX: %#x EBX: %#x ECX: %#x EDX: %#x\n",
			entry.function,
			entry.eax,
			entry.ebx,
			entry.ecx,
			entry.edx,
		)
	}
	defval = *c
	return defval, nil
}

func (k *kvm) setcpuid2(c *kvm_cpuid2) error {
	for _, v := range k.vcpus {
		if _, err := ioctl(uintptr(v.vcpufd), KVM_SET_CPUID2, uintptr(unsafe.Pointer(c))); err != nil {
			return fmt.Errorf("some thing went wrong in the cpuid setup error:%w", err)
		}
	}
	return nil
}

func (k *kvm) createVCPU(vcpunumber int) error {
	size, err := ioctl(uintptr(k.kvmfd), KVM_GET_VCPU_MMAP_SIZ, 0)
	if err != nil {
		return fmt.Errorf("get kvm memory size o error:%v", err)
	}
	for i := range vcpunumber {
		vcpufd, err := ioctl(uintptr(k.vmfd), KVM_CREATE_VCPU, uintptr(i))
		if err != nil {
			k.closevcpu()
			return fmt.Errorf("some thing went worg in vcpu creation: %w", err)
		}
		run, err := unix.Mmap(int(vcpufd), 0, int(size),
			unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
		if err != nil {
			unix.Close(int(vcpufd))
			k.closevcpu()
			return fmt.Errorf("mmap kvm_run %d: %w", i, err)
		}
		k.vcpus = append(k.vcpus, vcpu{vcpufd: int(vcpufd), run: run})
	}

	return nil
}

func (k *kvm) snapshotVCPUs() ([]kvm_regs, []kvm_sregs, error) {
	if len(k.vcpus) == 0 {
		return nil, nil, errors.New("kvm: no vCPU created")
	}
	regs, err := k.get_regs()
	if err != nil {
		return nil, nil, err
	}
	sregs, err := k.getSregs()
	if err != nil {
		return nil, nil, err
	}
	return regs, sregs, nil
}

func (k *kvm) restoreVCPUs(snap *KVMSnapshot) error {
	if err := k.createVCPU(len(snap.Regs)); err != nil {
		return err
	}
	if err := k.setSregs(snap.Sregs); err != nil {
		return err
	}
	return k.set_regs(snap.Regs)
}

func (k *kvm) closevcpu() {
	for _, v := range k.vcpus {
		if err := unix.Munmap(v.run); err != nil {
			slog.Error("failed to unmap vpu memory", "error", err)
		}

		if err := unix.Close(v.vcpufd); err != nil {
			slog.Error("failed to clsoe vcpu", "error", err) // it is was wrong he is an human not an coding agent it can be happend it is notrmal thats why we have ai agents
		}
	}
	k.vcpus = nil // it is was wrong he is an human not an coding agent it can be happend it is notrmal thats why we have ai agents
}
