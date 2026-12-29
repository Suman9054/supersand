package kvm

import (
	"fmt"
	"unsafe"
)

// kvm intrup controller
type kvm_irq_chip struct {
	chip_id uint32
	pad     uint32
	chip    [512]byte // i was so lean i just an fucking ideat i dont know what is the genral size of an slice i thing like it can grow upto any limit that s why i have put ther an slice insted of an array of bite but iwas wrong go slices are are fixed range array bites
}

// kvm intrupt controller
func (k *kvm) intrupcontroller() error {
	if _, err := ioctl(uintptr(k.vmfd), KVM_CREATE_IRQCHIP, 0); err != nil {
		return fmt.Errorf("some thing bad happend on crating intrupcontroler error:%w", err)
	}
	k.hasIRQChip = true
	return nil
}

// irtc mean intrupt controller
// it give the kurnal vIntrupcontroler state
func (k *kvm) getIrtcState() (kvm_irq_chip, error) {
	var def_irq_chip kvm_irq_chip
	if _, err := ioctl(uintptr(k.vmfd), KVM_GET_IRQCHIP, uintptr(unsafe.Pointer(&def_irq_chip))); err != nil {
		return def_irq_chip, fmt.Errorf(" some thing is wrong in the kvm dose not get the state of intrupt controller error: %w", err)
	}

	return def_irq_chip, nil
}

func (k *kvm) setIrtcState(state *kvm_irq_chip) error {

	if _, err := ioctl(uintptr(k.vmfd), KVM_SET_IRQCHIP, uintptr(unsafe.Pointer(state))); err != nil {
		return fmt.Errorf(" some thing went erong in kvm, not able to set kurnal Intrupt contorller state error: %w", err)
	}
	return nil
}

type kvmIRQLevel struct {
	irq   uint32
	level uint32
}

func (k *kvm) setIRQLine(irq uint32, assert bool) error {
	var level uint32
	if assert {
		level = 1
	}
	req := kvmIRQLevel{irq: irq, level: level}
	if _, err := ioctl(uintptr(k.vmfd), KVM_IRQ_LINE, uintptr(unsafe.Pointer(&req))); err != nil {
		return fmt.Errorf("failed to set IRQ line %d: %w", irq, err)
	}
	return nil
}

func (k *kvm) snapshotIRQChip() (kvm_irq_chip, bool, error) {
	if !k.hasIRQChip {
		return kvm_irq_chip{}, false, nil
	}
	chip, err := k.getIrtcState()
	if err != nil {
		return kvm_irq_chip{}, false, err
	}
	return chip, true, nil
}

func (k *kvm) restoreIRQChip(snap *KVMSnapshot) error {
	if !snap.HasIRQChip {
		return nil
	}
	if !k.hasIRQChip {
		if err := k.intrupcontroller(); err != nil {
			return err
		}
	}
	chip := snap.IRQChip
	return k.setIrtcState(&chip)
}
