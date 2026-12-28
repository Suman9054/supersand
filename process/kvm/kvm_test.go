package kvm

import (
	"encoding/binary"
	"testing"

	"golang.org/x/sys/unix"
)

// newTestKVM opens /dev/kvm and registers cleanup automatically.
func newTestKVM(t *testing.T) *kvm {
	t.Helper()

	if err := unix.Access("/dev/kvm", unix.R_OK|unix.W_OK); err != nil {
		t.Skipf("/dev/kvm not usable: %v", err)
	}

	k, err := NewKVM()
	if err != nil {
		t.Fatalf("NewKVM: %v", err)
	}
	t.Cleanup(func() { k.Close() })
	return k.(*kvm)
}

// newTestVM = newTestKVM + CreateVM.
func newTestVM(t *testing.T) *kvm {
	t.Helper()

	k := newTestKVM(t)
	if err := k.CreateVM(); err != nil {
		t.Fatalf("CreateVM: %v", err)
	}
	return k
}

func TestCreateVM(t *testing.T) {
	newTestVM(t)
}

func TestSetupBaseMemory(t *testing.T) {
	tests := []struct {
		name    string
		sizeMB  int
		wantErr bool
	}{
		{"1MB", 1, false},
		{"16MB", 16, false},
		{"100MB", 100, false},
		{"zero", 0, true},
		{"negative", -1, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			k := newTestVM(t)

			err := k.SetupbaseMemory(tc.sizeMB)
			if (err != nil) != tc.wantErr {
				t.Fatalf("SetupbaseMemory(%d) err=%v, wantErr=%v", tc.sizeMB, err, tc.wantErr)
			}
			if err == nil && k.memory.size != tc.sizeMB {
				t.Fatalf("size = %d, want %d", k.memory.size, tc.sizeMB)
			}
		})
	}
}

func requireKVM(t *testing.T) {
	t.Helper()
	if err := unix.Access("/dev/kvm", unix.R_OK|unix.W_OK); err != nil {
		t.Skipf("/dev/kvm not available: %v", err)
	}
}

func TestKVMSmokeOpen(t *testing.T) {
	requireKVM(t)

	k, err := NewKVM()
	if err != nil {
		t.Fatalf("NewKVM: %v", err)
	}
	defer k.Close()
}

func TestKVMSmokeCreateVM(t *testing.T) {
	requireKVM(t)

	k, err := NewKVM()
	if err != nil {
		t.Fatalf("NewKVM: %v", err)
	}
	defer k.Close()

	if err := k.CreateVM(); err != nil {
		t.Fatalf("CreateVM: %v", err)
	}
}

func TestRunX86AddFromMemory(t *testing.T) {
	k := newTestVM(t)
	if err := k.SetupbaseMemory(1); err != nil {
		t.Fatalf("SetupbaseMemory: %v", err)
	}
	if err := k.createVCPU(1); err != nil {
		t.Fatalf("createVCPU: %v", err)
	}

	const (
		codeAddr   = 0x1000
		numAAddr   = 0x2000
		numBAddr   = 0x2004
		resultAddr = 0x2008
		wantA      = uint16(17)
		wantB      = uint16(25)
		wantSum    = wantA + wantB
	)

	// 16-bit real-mode x86 machine code:
	//   mov ax, [0x2000]   ; A1 00 20
	//   add ax, [0x2004]   ; 03 06 04 20
	//   mov [0x2008], ax   ; A3 08 20
	//   hlt                ; F4
	code := []byte{
		0xA1, 0x00, 0x20,
		0x03, 0x06, 0x04, 0x20,
		0xA3, 0x08, 0x20,
		0xF4,
	}
	copy(k.memory.raw[codeAddr:], code)
	binary.LittleEndian.PutUint16(k.memory.raw[numAAddr:numAAddr+2], wantA)
	binary.LittleEndian.PutUint16(k.memory.raw[numBAddr:numBAddr+2], wantB)
	binary.LittleEndian.PutUint16(k.memory.raw[resultAddr:resultAddr+2], 0)

	sregs, err := k.getSregs()
	if err != nil {
		t.Fatalf("getSregs: %v", err)
	}
	sregs[0].cs.Selector = 0
	sregs[0].cs.Base = 0
	sregs[0].ds.Selector = 0
	sregs[0].ds.Base = 0
	if err := k.setSregs(sregs); err != nil {
		t.Fatalf("setSregs: %v", err)
	}

	regs := []kvm_regs{{
		rip:    codeAddr,
		rflags: 0x2,
	}}
	if err := k.set_regs(regs); err != nil {
		t.Fatalf("set_regs: %v", err)
	}

	before := binary.LittleEndian.Uint16(k.memory.raw[resultAddr : resultAddr+2])
	t.Logf("BEFORE KVM_RUN: mem[%#x]=%d, mem[%#x]=%d, mem[%#x]=%d", numAAddr, wantA, numBAddr, wantB, resultAddr, before)

	if err := k.Run(0, nil); err != nil {
		t.Fatalf("Run: %v", err)
	}

	got := binary.LittleEndian.Uint16(k.memory.raw[resultAddr : resultAddr+2])
	t.Logf("AFTER  KVM_RUN: mem[%#x]=%d (expected %d + %d = %d)", resultAddr, got, wantA, wantB, wantSum)
	if got != wantSum {
		t.Fatalf("VERIFY FAILED: guest memory[%#x] = %d, want %d (%d + %d)", resultAddr, got, wantSum, wantA, wantB)
	}
	t.Logf("VERIFY PASSED: %d + %d = %d", wantA, wantB, got)
}

func TestLoadKurnelInKvm(t *testing.T) {
	k := newTestVM(t)

	if err := k.SetupbaseMemory(10); err != nil {
		t.Fatalf("failed to setup base memory %w", err)
	}

	if err := k.createVCPU(1); err != nil {
		t.Fatalf("%w", err)
	}
	if err := k.setupclock(&kvm_clock_data{clocks: 0}); err != nil {
		t.Fatalf("%w", err)
	}
}
