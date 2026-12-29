package kvm

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"
)

func TestRunAndResumeValidation(t *testing.T) {
	k := &kvm{vmfd: 1}
	if err := k.Run(); err == nil {
		t.Fatal("expected Run to fail without vCPUs")
	}
	if err := k.Resume(); err == nil {
		t.Fatal("expected Resume to fail without vCPUs")
	}

	k.vcpus = []vcpu{{vcpufd: -1, run: make([]byte, kvmRunMinSize)}}
	k.running.Store(true)
	if err := k.Run(); err == nil {
		t.Fatal("expected Run to fail when already running")
	}
	if err := k.Resume(); err == nil {
		t.Fatal("expected Resume to fail when already running")
	}
}

func TestStopValidationAndImmediateExit(t *testing.T) {
	noVM := &kvm{}
	if err := noVM.Stop(); err == nil {
		t.Fatal("expected Stop to fail when VM is not created")
	}

	runBuf := make([]byte, kvmRunMinSize)
	k := &kvm{
		vmfd:  1,
		vcpus: []vcpu{{vcpufd: -1, run: runBuf}},
	}
	k.running.Store(true)
	if err := k.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if !k.stopped.Load() {
		t.Fatal("expected stopped flag to be set after Stop")
	}
	if runBuf[kvmRunImmediateExitOff] != 1 {
		t.Fatalf("immediate_exit = %d, want 1", runBuf[kvmRunImmediateExitOff])
	}
}

func TestSnapshotValidation(t *testing.T) {
	noMem := &kvm{vmfd: 1, vcpus: []vcpu{{vcpufd: -1}}}
	if _, err := noMem.Snapshot(); err == nil {
		t.Fatal("expected Snapshot to fail when memory is missing")
	}

	noVCPU := &kvm{
		vmfd:   1,
		memory: kvmbaseMemory{size: 1, raw: make([]byte, 1<<20)},
	}
	if _, err := noVCPU.Snapshot(); err == nil {
		t.Fatal("expected Snapshot to fail when vCPUs are missing")
	}
}

func TestSnapshotMemoryDeepCopy(t *testing.T) {
	raw := make([]byte, 1<<20)
	copy(raw[0x100:], []byte("hello-snapshot"))
	k := &kvm{memory: kvmbaseMemory{size: 1, raw: raw}}

	sizeMB, memCopy, err := k.memory.snapshotMemory()
	if err != nil {
		t.Fatalf("snapshotMemory: %v", err)
	}
	if sizeMB != 1 {
		t.Fatalf("sizeMB = %d, want 1", sizeMB)
	}
	if !bytes.Equal(memCopy[0x100:0x10e], []byte("hello-snapshot")) {
		t.Fatalf("snapshot memory mismatch: %q", memCopy[0x100:0x10e])
	}

	// Mutating live guest RAM must not affect the snapshot copy.
	copy(k.memory.raw[0x100:], []byte("changed-memory"))
	if !bytes.Equal(memCopy[0x100:0x10e], []byte("hello-snapshot")) {
		t.Fatal("snapshot memory was not deep-copied")
	}
}

func TestRestoreKVMValidation(t *testing.T) {
	k := &kvm{vmfd: 1}
	tests := []struct {
		name string
		snap *KVMSnapshot
	}{
		{"nil_snapshot", nil},
		{"zero_memory_size", &KVMSnapshot{MemorySizeMB: 0, Regs: []kvm_regs{{}}, Sregs: []kvm_sregs{{}}}},
		{"wrong_memory_len", &KVMSnapshot{MemorySizeMB: 1, Memory: make([]byte, 16), Regs: []kvm_regs{{}}, Sregs: []kvm_sregs{{}}}},
		{"empty_regs", &KVMSnapshot{MemorySizeMB: 1, Memory: make([]byte, 1<<20)}},
		{"mismatched_regs_sregs", &KVMSnapshot{MemorySizeMB: 1, Memory: make([]byte, 1<<20), Regs: []kvm_regs{{}}, Sregs: nil}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := k.RestoreKVM(tc.snap); err == nil {
				t.Fatalf("expected RestoreKVM(%s) to fail", tc.name)
			}
		})
	}
}

func TestRunStopResumeKVM(t *testing.T) {
	k := newTestVM(t)
	if err := k.SetupbaseMemory(1); err != nil {
		t.Fatalf("SetupbaseMemory: %v", err)
	}
	if err := k.createVCPU(1); err != nil {
		t.Fatalf("createVCPU: %v", err)
	}

	const (
		codeAddr    = 0x1000
		counterAddr = 0x2000
	)
	// 16-bit real-mode loop:
	//   inc word [0x2000]  ; FF 06 00 20
	//   jmp short -6       ; EB FA
	code := []byte{0xFF, 0x06, 0x00, 0x20, 0xEB, 0xFA}
	copy(k.memory.raw[codeAddr:], code)

	sregs, err := k.getSregs()
	if err != nil {
		t.Fatalf("getSregs: %v", err)
	}
	sregs[0].cs.Selector, sregs[0].cs.Base = 0, 0
	sregs[0].ds.Selector, sregs[0].ds.Base = 0, 0
	if err := k.setSregs(sregs); err != nil {
		t.Fatalf("setSregs: %v", err)
	}
	if err := k.set_regs([]kvm_regs{{rip: codeAddr, rflags: 0x2}}); err != nil {
		t.Fatalf("set_regs: %v", err)
	}

	runOnce := func(fn func() error) {
		done := make(chan error, 1)
		go func() { done <- fn() }()
		time.Sleep(15 * time.Millisecond)
		if err := k.Stop(); err != nil {
			t.Fatalf("Stop: %v", err)
		}
		if err := <-done; err != nil {
			t.Fatalf("guest loop returned error: %v", err)
		}
	}

	runOnce(k.Run)
	afterRun := binary.LittleEndian.Uint16(k.memory.raw[counterAddr : counterAddr+2])
	if afterRun == 0 {
		t.Fatal("expected counter to advance during Run")
	}

	runOnce(k.Resume)
	afterResume := binary.LittleEndian.Uint16(k.memory.raw[counterAddr : counterAddr+2])
	if afterResume == afterRun {
		t.Fatalf("expected counter to advance during Resume (stayed %d)", afterResume)
	}
}

func TestSnapshotAndRestoreKVM(t *testing.T) {
	k := newTestVM(t)
	if err := k.SetupbaseMemory(1); err != nil {
		t.Fatalf("SetupbaseMemory: %v", err)
	}
	if err := k.createVCPU(1); err != nil {
		t.Fatalf("createVCPU: %v", err)
	}
	if err := k.setupclock(&kvm_clock_data{clocks: 12345}); err != nil {
		t.Fatalf("setupclock: %v", err)
	}

	const (
		codeAddr   = 0x1000
		resultAddr = 0x2000
	)
	// mov word [0x2000], 42 ; C7 06 00 20 2A 00
	// hlt                   ; F4
	code := []byte{0xC7, 0x06, 0x00, 0x20, 0x2A, 0x00, 0xF4}
	copy(k.memory.raw[codeAddr:], code)

	sregs, err := k.getSregs()
	if err != nil {
		t.Fatalf("getSregs: %v", err)
	}
	sregs[0].cs.Selector, sregs[0].cs.Base = 0, 0
	sregs[0].ds.Selector, sregs[0].ds.Base = 0, 0
	if err := k.setSregs(sregs); err != nil {
		t.Fatalf("setSregs: %v", err)
	}
	if err := k.set_regs([]kvm_regs{{rip: codeAddr, rflags: 0x2}}); err != nil {
		t.Fatalf("set_regs: %v", err)
	}
	if err := k.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}

	snap, err := k.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if got := binary.LittleEndian.Uint16(snap.Memory[resultAddr : resultAddr+2]); got != 42 {
		t.Fatalf("snapshot mem[%#x] = %d, want 42", resultAddr, got)
	}

	// Mutate live memory after snapshot to verify restore uses the saved copy.
	binary.LittleEndian.PutUint16(k.memory.raw[resultAddr:resultAddr+2], 999)

	k2 := newTestVM(t)
	if err := k2.RestoreKVM(snap); err != nil {
		t.Fatalf("RestoreKVM: %v", err)
	}
	if got := binary.LittleEndian.Uint16(k2.memory.raw[resultAddr : resultAddr+2]); got != 42 {
		t.Fatalf("restored mem[%#x] = %d, want 42", resultAddr, got)
	}

	gotRegs, err := k2.get_regs()
	if err != nil {
		t.Fatalf("restored get_regs: %v", err)
	}
	if gotRegs[0].rip != snap.Regs[0].rip {
		t.Fatalf("restored rip = %#x, want %#x", gotRegs[0].rip, snap.Regs[0].rip)
	}
}
