package virtio

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func mmioWrite32(m *MMIO, off uint64, val uint32) {
	var buf [4]byte
	binary.LittleEndian.PutUint32(buf[:], val)
	m.Write(off, buf[:])
}

func mmioRead32(m *MMIO, off uint64) uint32 {
	var buf [4]byte
	m.Read(off, buf[:])
	return binary.LittleEndian.Uint32(buf[:])
}

func writeDesc(mem []byte, table uint64, idx uint16, d desc) {
	off := table + uint64(idx)*descSize
	binary.LittleEndian.PutUint64(mem[off:off+8], d.addr)
	binary.LittleEndian.PutUint32(mem[off+8:off+12], d.len)
	binary.LittleEndian.PutUint16(mem[off+12:off+14], d.flags)
	binary.LittleEndian.PutUint16(mem[off+14:off+16], d.next)
}

func pushAvail(mem []byte, avail uint64, size uint16, head uint16) {
	idx := binary.LittleEndian.Uint16(mem[avail+2 : avail+4])
	slot := uint64(idx % size)
	binary.LittleEndian.PutUint16(mem[avail+ringHdrSize+slot*2:avail+ringHdrSize+slot*2+2], head)
	binary.LittleEndian.PutUint16(mem[avail+2:avail+4], idx+1)
}

func readUsed(mem []byte, used uint64, slot uint16) (idx uint16, id uint32, length uint32) {
	idx = binary.LittleEndian.Uint16(mem[used+2 : used+4])
	off := used + ringHdrSize + uint64(slot)*usedElSize
	id = binary.LittleEndian.Uint32(mem[off : off+4])
	length = binary.LittleEndian.Uint32(mem[off+4 : off+8])
	return idx, id, length
}

func setupQueue(m *MMIO, qSel uint32, size uint32, descAddr, availAddr, usedAddr uint64) {
	mmioWrite32(m, regQueueSel, qSel)
	mmioWrite32(m, regQueueNum, size)
	mmioWrite32(m, regQueueDescLow, uint32(descAddr))
	mmioWrite32(m, regQueueDescHigh, uint32(descAddr>>32))
	mmioWrite32(m, regQueueAvailLow, uint32(availAddr))
	mmioWrite32(m, regQueueAvailHigh, uint32(availAddr>>32))
	mmioWrite32(m, regQueueUsedLow, uint32(usedAddr))
	mmioWrite32(m, regQueueUsedHigh, uint32(usedAddr>>32))
	mmioWrite32(m, regQueueReady, 1)
}

func handshake(t *testing.T, m *MMIO) {
	t.Helper()
	if got := mmioRead32(m, regMagicValue); got != mmioMagic {
		t.Fatalf("magic = %#x, want %#x", got, mmioMagic)
	}
	if got := mmioRead32(m, regVersion); got != mmioVersion {
		t.Fatalf("version = %d, want %d", got, mmioVersion)
	}
	if got := mmioRead32(m, regDeviceID); got != deviceIDConsole {
		t.Fatalf("deviceID = %d, want %d", got, deviceIDConsole)
	}
	mmioWrite32(m, regStatus, statusAcknowledge)
	mmioWrite32(m, regStatus, statusAcknowledge|statusDriver)
	mmioWrite32(m, regDeviceFeaturesSel, 1)
	fHi := mmioRead32(m, regDeviceFeatures)
	if fHi != 1 {
		t.Fatalf("features[1] = %#x, want 0x1 (VIRTIO_F_VERSION_1)", fHi)
	}
	mmioWrite32(m, regDriverFeaturesSel, 1)
	mmioWrite32(m, regDriverFeatures, fHi)
	mmioWrite32(m, regStatus, statusAcknowledge|statusDriver|statusFeaturesOK)
	if mmioRead32(m, regStatus)&statusFeaturesOK == 0 {
		t.Fatal("FEATURES_OK was not accepted")
	}
	mmioWrite32(m, regStatus, statusAcknowledge|statusDriver|statusFeaturesOK|statusDriverOK)
}

func TestConsoleTXChainAndIRQ(t *testing.T) {
	mem := make([]byte, 64*1024)
	var out bytes.Buffer
	var irqStates []bool

	c := NewConsole(mem, &out, func(assert bool) { irqStates = append(irqStates, assert) })
	handshake(t, c.MMIO)

	const (
		qSize     = 8
		txDesc    = 0x1000
		txAvail   = 0x2000
		txUsed    = 0x3000
		buf1Addr  = 0x4000
		buf2Addr  = 0x4100
		firstPart = "hello, "
		lastPart  = "virtio!"
	)
	setupQueue(c.MMIO, txQueueIdx, qSize, txDesc, txAvail, txUsed)
	copy(mem[buf1Addr:], firstPart)
	copy(mem[buf2Addr:], lastPart)

	writeDesc(mem, txDesc, 0, desc{addr: buf1Addr, len: uint32(len(firstPart)), flags: descFlagNext, next: 1})
	writeDesc(mem, txDesc, 1, desc{addr: buf2Addr, len: uint32(len(lastPart))})
	pushAvail(mem, txAvail, qSize, 0)
	mmioWrite32(c.MMIO, regQueueNotify, txQueueIdx)

	if got := out.String(); got != firstPart+lastPart {
		t.Fatalf("tx output = %q, want %q", got, firstPart+lastPart)
	}
	usedIdx, id, length := readUsed(mem, txUsed, 0)
	if usedIdx != 1 || id != 0 || length != 0 {
		t.Fatalf("used = (idx=%d, id=%d, len=%d), want (1, 0, 0)", usedIdx, id, length)
	}
	if mmioRead32(c.MMIO, regInterruptStatus) != irqUsedBuffer {
		t.Fatal("expected irqUsedBuffer set")
	}
	mmioWrite32(c.MMIO, regInterruptACK, irqUsedBuffer)
	if mmioRead32(c.MMIO, regInterruptStatus) != 0 {
		t.Fatal("expected interrupt status cleared after ACK")
	}
	if len(irqStates) != 2 || !irqStates[0] || irqStates[1] {
		t.Fatalf("irqStates = %v, want [true false]", irqStates)
	}
}

func TestConsoleRXAndPendingInput(t *testing.T) {
	mem := make([]byte, 64*1024)
	var irqCount int
	c := NewConsole(mem, nil, func(assert bool) {
		if assert {
			irqCount++
		}
	})
	handshake(t, c.MMIO)

	const (
		qSize   = 8
		rxDesc  = 0x1000
		rxAvail = 0x2000
		rxUsed  = 0x3000
		rxBuf   = 0x4000
	)
	setupQueue(c.MMIO, rxQueueIdx, qSize, rxDesc, rxAvail, rxUsed)

	// Queue input before guest posts a buffer.
	c.WriteInput([]byte("ping"))
	if irqCount != 0 {
		t.Fatalf("unexpected irq before RX buffer was posted")
	}

	writeDesc(mem, rxDesc, 0, desc{addr: rxBuf, len: 16, flags: descFlagWrite})
	pushAvail(mem, rxAvail, qSize, 0)
	mmioWrite32(c.MMIO, regQueueNotify, rxQueueIdx)

	if got := string(mem[rxBuf : rxBuf+4]); got != "ping" {
		t.Fatalf("rx buffer = %q, want %q", got, "ping")
	}
	usedIdx, id, length := readUsed(mem, rxUsed, 0)
	if usedIdx != 1 || id != 0 || length != 4 {
		t.Fatalf("used = (idx=%d, id=%d, len=%d), want (1, 0, 4)", usedIdx, id, length)
	}
	if irqCount != 1 {
		t.Fatalf("irqCount = %d, want 1", irqCount)
	}

	// Host input arriving after a writable buffer is already posted delivers immediately.
	writeDesc(mem, rxDesc, 1, desc{addr: rxBuf + 32, len: 16, flags: descFlagWrite})
	pushAvail(mem, rxAvail, qSize, 1)
	c.WriteInput([]byte("pong"))
	if got := string(mem[rxBuf+32 : rxBuf+36]); got != "pong" {
		t.Fatalf("rx buffer 2 = %q, want %q", got, "pong")
	}
	usedIdx, id, length = readUsed(mem, rxUsed, 1)
	if usedIdx != 2 || id != 1 || length != 4 {
		t.Fatalf("used[1] = (idx=%d, id=%d, len=%d), want (2, 1, 4)", usedIdx, id, length)
	}
}

func TestConsoleBoundsCheckAndReset(t *testing.T) {
	mem := make([]byte, 64*1024)
	var out bytes.Buffer
	c := NewConsole(mem, &out, nil)
	handshake(t, c.MMIO)

	const (
		qSize   = 8
		txDesc  = 0x1000
		txAvail = 0x2000
		txUsed  = 0x3000
	)
	setupQueue(c.MMIO, txQueueIdx, qSize, txDesc, txAvail, txUsed)
	writeDesc(mem, txDesc, 0, desc{addr: uint64(len(mem)), len: 32})
	pushAvail(mem, txAvail, qSize, 0)
	mmioWrite32(c.MMIO, regQueueNotify, txQueueIdx)

	if out.Len() != 0 {
		t.Fatalf("expected no output for out-of-bounds descriptor, got %q", out.String())
	}

	mmioWrite32(c.MMIO, regStatus, 0)
	if mmioRead32(c.MMIO, regStatus) != 0 {
		t.Fatal("expected status reset to 0")
	}
	mmioWrite32(c.MMIO, regQueueSel, txQueueIdx)
	if mmioRead32(c.MMIO, regQueueReady) != 0 {
		t.Fatal("expected queue ready cleared on reset")
	}
}
