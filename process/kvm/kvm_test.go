package kvm

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/suman9054/supersand/assets"
	rootfs "github.com/suman9054/supersand/process/filesystem"
	//"github.com/suman9054/supersand/process/virtio"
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

	if err := k.Run(); err != nil {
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
	const memMB = 256

	if err := k.SetupbaseMemory(memMB); err != nil {
		t.Fatalf("failed to setup base memory: %v", err)
	}
	if err := k.createVCPU(1); err != nil {
		t.Fatalf("createVCPU: %v", err)
	}
	if err := k.setupclock(&kvm_clock_data{clocks: 0}); err != nil {
		t.Fatalf("setupclock: %v", err)
	}

	initrd := rootfs.BuildRootfs(nil)
	if err := k.LoadKurnel(memMB, initrd, cmdline); err != nil {
		t.Fatalf("LoadKurnel: %v", err)
	}

	bp := k.memory.AcessMemory(bootParams, bootParams+4096)
	if got := string(bp[0x202:0x206]); got != "HdrS" {
		t.Fatalf("boot_params magic = %q, want %q", got, "HdrS")
	}
	if bp[0x210] != 0xff {
		t.Fatalf("loader type = %#x, want 0xff", bp[0x210])
	}
	if got := binary.LittleEndian.Uint32(bp[0x218:0x21c]); got != initrdAt {
		t.Fatalf("ramdisk_image = %#x, want %#x", got, uint32(initrdAt))
	}
	if got := binary.LittleEndian.Uint32(bp[0x21c:0x220]); got != uint32(len(initrd)) {
		t.Fatalf("ramdisk_size = %d, want %d", got, len(initrd))
	}
	if got := binary.LittleEndian.Uint32(bp[0x228:0x22c]); got != cmdlineAt {
		t.Fatalf("cmd_line_ptr = %#x, want %#x", got, uint32(cmdlineAt))
	}
	if bp[0x1e8] != 2 {
		t.Fatalf("e820_entries = %d, want 2", bp[0x1e8])
	}
	if got := string(k.memory.AcessMemory(cmdlineAt, cmdlineAt+uint64(len(cmdline)))); got != cmdline {
		t.Fatalf("cmdline = %q, want %q", got, cmdline)
	}
	if got := k.memory.AcessMemory(initrdAt, initrdAt+uint64(len(initrd))); !bytes.Equal(got, initrd) {
		t.Fatal("initrd bytes in guest memory do not match rootfs output")
	}

	bz := assets.Akurnel
	setup := int(bz[0x1f1])
	if setup == 0 {
		setup = 4
	}
	off := (setup + 1) * 512
	payload := bz[off:]
	if got := k.memory.AcessMemory(kernelAt, kernelAt+uint64(len(payload))); !bytes.Equal(got, payload) {
		t.Fatal("kernel payload in guest memory does not match assets.Akurnel")
	}
}

func TestBootLinuxKernel(t *testing.T) {
	k := newTestVM(t)
	const memMB = 256

	if err := k.SetupbaseMemory(memMB); err != nil {
		t.Fatalf("SetupbaseMemory: %v", err)
	}
	if err := k.setTSSaddr(); err != nil {
		t.Fatalf("setTSSaddr: %v", err)
	}
	if err := k.setIdentymap(0xfffbc000); err != nil {
		t.Fatalf("setIdentymap: %v", err)
	}
	if err := k.intrupcontroller(); err != nil {
		t.Fatalf("intrupcontroller: %v", err)
	}
	if err := k.creatPTI2([64]byte{1}); err != nil {
		t.Fatalf("creatPTI2: %v", err)
	}
	if err := k.createVCPU(1); err != nil {
		t.Fatalf("createVCPU: %v", err)
	}
	cpuid, err := k.getsuportedcpuid()
	if err != nil {
		t.Fatalf("getsuportedcpuid: %v", err)
	}
	if err := k.setcpuid2(&cpuid); err != nil {
		t.Fatalf("setcpuid2: %v", err)
	}
	if err := k.setupclock(&kvm_clock_data{clocks: 0}); err != nil {
		t.Fatalf("setupclock: %v", err)
	}

	initBin := buildTestInit(t)
	initrd := rootfs.BuildRootfs(initBin)
	if err := k.LoadKurnel(memMB, initrd, cmdline); err != nil {
		t.Fatalf("LoadKurnel: %v", err)
	}

	sregs, err := k.getSregs()
	if err != nil {
		t.Fatalf("getSregs: %v", err)
	}
	codeSeg := kvm_segment{
		Base:     0,
		Limit:    0xffffffff,
		Selector: 0x08,
		Type:     0x0b, // execute/read, accessed
		Present:  1,
		DB:       1, // 32-bit
		S:        1, // code/data
		G:        1, // 4 KiB granularity
	}
	dataSeg := kvm_segment{
		Base:     0,
		Limit:    0xffffffff,
		Selector: 0x10,
		Type:     0x03, // read/write, accessed
		Present:  1,
		DB:       1,
		S:        1,
		G:        1,
	}
	sregs[0].cs = codeSeg
	sregs[0].ds = dataSeg
	sregs[0].es = dataSeg
	sregs[0].fs = dataSeg
	sregs[0].gs = dataSeg
	sregs[0].ss = dataSeg
	sregs[0].cr0 |= 0x1 // protected mode
	if err := k.setSregs(sregs); err != nil {
		t.Fatalf("setSregs: %v", err)
	}

	regs := []kvm_regs{{
		rip:    kernelAt,
		rsi:    bootParams,
		rflags: 0x2,
	}}
	if err := k.set_regs(regs); err != nil {
		t.Fatalf("set_regs: %v", err)
	}

	var bootLog bytes.Buffer
	k.serial = &bootLog
	defer func() {
		t.Logf("KERNEL SERIAL OUTPUT:\n%s", decodeASCII(bootLog.Bytes()))
	}()

	if err := k.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func buildTestInit(t *testing.T) []byte {
	t.Helper()
	outPath := filepath.Join(t.TempDir(), "init")
	cmd := exec.Command("gcc", "-static", "-O2", "-o", outPath, filepath.Join("test_init", "kvm_testInit.c"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile test/kvm_testInit.c: %v\n%s", err, out)
	}
	initBin, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read compiled init: %v", err)
	}
	return initBin
}

/*
// this is an shity code i dont why i have west ai tokens in this.

func TestBootLinuxKernelWithVirtio(t *testing.T) {
	k := newTestVM(t)
	const memMB = 256

	if err := k.SetupbaseMemory(memMB); err != nil {
		t.Fatalf("SetupbaseMemory: %v", err)
	}
	if err := k.setTSSaddr(); err != nil {
		t.Fatalf("setTSSaddr: %v", err)
	}
	if err := k.setIdentymap(0xfffbc000); err != nil {
		t.Fatalf("setIdentymap: %v", err)
	}
	if err := k.intrupcontroller(); err != nil {
		t.Fatalf("intrupcontroller: %v", err)
	}
	if err := k.creatPTI2([64]byte{1}); err != nil {
		t.Fatalf("creatPTI2: %v", err)
	}
	if err := k.createVCPU(1); err != nil {
		t.Fatalf("createVCPU: %v", err)
	}
	cpuid, err := k.getsuportedcpuid()
	if err != nil {
		t.Fatalf("getsuportedcpuid: %v", err)
	}
	if err := k.setcpuid2(&cpuid); err != nil {
		t.Fatalf("setcpuid2: %v", err)
	}
	if err := k.setupclock(&kvm_clock_data{clocks: 0}); err != nil {
		t.Fatalf("setupclock: %v", err)
	}

	initrd := rootfs.BuildRootfs(nil)
	if err := k.LoadKurnel(memMB, initrd, cmdwithvirtio); err != nil {
		t.Fatalf("LoadKurnel: %v", err)
	}

	sregs, err := k.getSregs()
	if err != nil {
		t.Fatalf("getSregs: %v", err)
	}
	codeSeg := kvm_segment{
		Base:     0,
		Limit:    0xffffffff,
		Selector: 0x08,
		Type:     0x0b,
		Present:  1,
		DB:       1,
		S:        1,
		G:        1,
	}
	dataSeg := kvm_segment{
		Base:     0,
		Limit:    0xffffffff,
		Selector: 0x10,
		Type:     0x03,
		Present:  1,
		DB:       1,
		S:        1,
		G:        1,
	}
	sregs[0].cs = codeSeg
	sregs[0].ds = dataSeg
	sregs[0].es = dataSeg
	sregs[0].fs = dataSeg
	sregs[0].gs = dataSeg
	sregs[0].ss = dataSeg
	sregs[0].cr0 |= 0x1
	if err := k.setSregs(sregs); err != nil {
		t.Fatalf("setSregs: %v", err)
	}

	regs := []kvm_regs{{
		rip:    kernelAt,
		rsi:    bootParams,
		rflags: 0x2,
	}}
	if err := k.set_regs(regs); err != nil {
		t.Fatalf("set_regs: %v", err)
	}

	var virtioLog bytes.Buffer
	k.serial = os.Stdout
	con := virtio.NewConsole(k.memory.raw, io.MultiWriter(&virtioLog, os.Stdout), func(assert bool) {
		if err := k.setIRQLine(virtioConsoleIRQ, assert); err != nil {
			t.Errorf("setIRQLine(%d, %v): %v", virtioConsoleIRQ, assert, err)
		}
	})
	defer func() {
		t.Logf("VIRTIO CONSOLE OUTPUT:\n%s", decodeASCII(virtioLog.Bytes()))
	}()

	if err := k.Run(0, virtioMMIOHandler(con)); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func virtioMMIOHandler(con *virtio.Console) MMIOHandler {
	return func(physAddr uint64, data []byte, isWrite bool) {
		if physAddr < virtioConsoleAddr || physAddr >= virtioConsoleAddr+virtioConsoleSize {
			if !isWrite {
				clear(data)
			}
			return
		}
		off := physAddr - virtioConsoleAddr
		fmt.Printf("[MMIO] off=%#x write=%v len=%d\n", off, isWrite, len(data))
		if isWrite {
			con.MMIO.Write(off, data)
		} else {
			con.MMIO.Read(off, data)
		}
	}
}

func TestVirtioMMIODispatch(t *testing.T) {
	mem := make([]byte, 4096)
	con := virtio.NewConsole(mem, nil, nil)
	handler := virtioMMIOHandler(con)

	readReg := func(off uint64) uint32 {
		var buf [4]byte
		handler(virtioConsoleAddr+off, buf[:], false)
		return binary.LittleEndian.Uint32(buf[:])
	}

	if got := readReg(0x000); got != 0x74726976 {
		t.Fatalf("magic = %#x, want 0x74726976 (virt)", got)
	}
	if got := readReg(0x004); got != 2 {
		t.Fatalf("version = %d, want 2", got)
	}
	if got := readReg(0x008); got != 3 {
		t.Fatalf("deviceID = %d, want 3 (console)", got)
	}

	// Out-of-range MMIO read must return zero bytes without touching console.
	out := []byte{0xaa, 0xbb, 0xcc, 0xdd}
	handler(virtioConsoleAddr+virtioConsoleSize, out, false)
	if !bytes.Equal(out, []byte{0, 0, 0, 0}) {
		t.Fatalf("out-of-range MMIO read = %x, want 00000000", out)
	}
}

*/

// Temporary test helper: converts raw ASCII bytes into printable text.
func decodeASCII(data []byte) string {
	var out bytes.Buffer
	for _, b := range data {
		switch {
		case b == '\r':
			continue
		case b == '\n' || b == '\t' || (b >= 0x20 && b <= 0x7e):
			out.WriteByte(b)
		default:
			out.WriteByte('.')
		}
	}
	return out.String()
}

func TestDecodeASCII(t *testing.T) {
	tests := []struct {
		name string
		in   []byte
		want string
	}{
		{"empty", nil, ""},
		{"printable", []byte{72, 101, 108, 108, 111}, "Hello"},
		{"crlf_and_tab", []byte{'O', 'K', '\r', '\n', '\t', '!'}, "OK\n\t!"},
		{"non_printable", []byte{0x00, 0x07, 'A', 0x7f, 0xff, 'B'}, "..A..B"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := decodeASCII(tc.in); got != tc.want {
				t.Fatalf("decodeASCII(%v) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
