package kvm

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func makeIORun(dir, size uint8, port uint16, count uint32, payload []byte) []byte {
	const dataOff = 0x100
	run := make([]byte, dataOff+len(payload)+16)
	binary.LittleEndian.PutUint32(run[kvmRunExitReasonOff:kvmRunExitReasonOff+4], KVM_EXIT_IO)
	run[32] = dir
	run[33] = size
	binary.LittleEndian.PutUint16(run[34:36], port)
	binary.LittleEndian.PutUint32(run[36:40], count)
	binary.LittleEndian.PutUint64(run[40:48], dataOff)
	copy(run[dataOff:], payload)
	return run
}

func TestHandleIOSerialCOM1(t *testing.T) {
	var out bytes.Buffer
	k := &kvm{serial: &out}

	// Single byte OUT to COM1 data register.
	if err := k.handleIO(makeIORun(1, 1, 0x3f8, 1, []byte("H"))); err != nil {
		t.Fatalf("handleIO single OUT: %v", err)
	}
	// Multi-byte OUT (e.g. rep outsb) to COM1 data register.
	if err := k.handleIO(makeIORun(1, 1, 0x3f8, 3, []byte("i!\n"))); err != nil {
		t.Fatalf("handleIO multi OUT: %v", err)
	}
	if got := out.String(); got != "Hi!\n" {
		t.Fatalf("serial output = %q, want %q", got, "Hi!\n")
	}

	// DLAB set via LCR (0x3fb) must suppress baud divisor writes to 0x3f8.
	if err := k.handleIO(makeIORun(1, 1, 0x3fb, 1, []byte{0x80})); err != nil {
		t.Fatalf("handleIO LCR DLAB on: %v", err)
	}
	if err := k.handleIO(makeIORun(1, 1, 0x3f8, 1, []byte{0x0c})); err != nil {
		t.Fatalf("handleIO divisor byte: %v", err)
	}
	if got := out.String(); got != "Hi!\n" {
		t.Fatalf("DLAB byte leaked into serial output: %q", got)
	}

	// Clearing DLAB re-enables serial output.
	if err := k.handleIO(makeIORun(1, 1, 0x3fb, 1, []byte{0x03})); err != nil {
		t.Fatalf("handleIO LCR DLAB off: %v", err)
	}
	if err := k.handleIO(makeIORun(1, 1, 0x3f8, 2, []byte("OK"))); err != nil {
		t.Fatalf("handleIO post-DLAB OUT: %v", err)
	}
	if got := out.String(); got != "Hi!\nOK" {
		t.Fatalf("serial output = %q, want %q", got, "Hi!\nOK")
	}

	// IN from COM1 LSR (0x3fd) reports transmitter ready (0x60).
	lsrRun := makeIORun(0, 1, 0x3fd, 1, []byte{0x00})
	if err := k.handleIO(lsrRun); err != nil {
		t.Fatalf("handleIO LSR IN: %v", err)
	}
	if got := lsrRun[0x100]; got != 0x60 {
		t.Fatalf("COM1 LSR = %#x, want 0x60", got)
	}

	// IN from an unknown port returns 0.
	otherRun := makeIORun(0, 1, 0x80, 1, []byte{0xff})
	if err := k.handleIO(otherRun); err != nil {
		t.Fatalf("handleIO other IN: %v", err)
	}
	if got := otherRun[0x100]; got != 0 {
		t.Fatalf("unknown port IN = %#x, want 0", got)
	}
}

func TestHandleIOBoundsCheck(t *testing.T) {
	k := &kvm{}
	run := make([]byte, kvmRunMinSize)
	run[32] = 1
	run[33] = 4
	binary.LittleEndian.PutUint16(run[34:36], 0x3f8)
	binary.LittleEndian.PutUint32(run[36:40], 10)
	binary.LittleEndian.PutUint64(run[40:48], 0x1000)

	if err := k.handleIO(run); err == nil {
		t.Fatal("expected error for out-of-bounds KVM_EXIT_IO data offset")
	}
}

func TestHandelKvmExitsStopsOnHltAndReset(t *testing.T) {
	k := &kvm{}

	hltRun := make([]byte, kvmRunMinSize)
	binary.LittleEndian.PutUint32(hltRun[kvmRunExitReasonOff:], KVM_EXIT_HLT)
	done, err := k.handelKvmExits(hltRun, nil)
	if err != nil {
		t.Fatalf("KVM_EXIT_HLT returned unexpected error: %v", err)
	}
	if !done {
		t.Fatal("expected KVM_EXIT_HLT to stop Run loop")
	}

	resetRun := makeIORun(kvmExitIOOut, 1, i8042CmdPort, 1, []byte{i8042Reset})
	done, err = k.handelKvmExits(resetRun, nil)
	if err != nil {
		t.Fatalf("i8042 reset returned unexpected error: %v", err)
	}
	if !done {
		t.Fatal("expected i8042 reset to stop Run loop")
	}
}
