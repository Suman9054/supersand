package virtio

import (
	"fmt"
	"io"
)

const (
	deviceIDConsole = 3
	rxQueueIdx      = 0
	txQueueIdx      = 1
	defaultQueueMax = 256
)

// Console is a single-port VirtIO-console device backed by VirtIO-MMIO v2.
type Console struct {
	MMIO *MMIO
	out  io.Writer
	rx   []byte
}

// NewConsole creates a VirtIO-console attached to guest RAM.
// Output from the guest is written to out; onIRQ is called to assert/deassert the interrupt line.
func NewConsole(guestMem []byte, out io.Writer, onIRQ func(assert bool)) *Console {
	c := &Console{out: out}
	c.MMIO = newMMIO(deviceIDConsole, 0, []uint16{defaultQueueMax, defaultQueueMax}, guestMem, onIRQ)
	c.MMIO.onNotify = c.handleNotify
	return c
}

// WriteInput queues host bytes for the guest RX queue and injects an interrupt if delivered.
func (c *Console) WriteInput(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	var raiseIRQ bool
	c.MMIO.mu.Lock()
	c.rx = append(c.rx, data...)
	if c.MMIO.status&statusDriverOK != 0 {
		if c.drainRXLocked() {
			c.MMIO.interruptStatus |= irqUsedBuffer
			raiseIRQ = true
		}
	}
	c.MMIO.mu.Unlock()

	if raiseIRQ && c.MMIO.onIRQ != nil {
		c.MMIO.onIRQ(true)
	}
	return len(data)
}

func (c *Console) handleNotify(qIdx int) bool {
	switch qIdx {
	case rxQueueIdx:
		return c.drainRXLocked()
	case txQueueIdx:
		return c.drainTXLocked()
	default:
		return false
	}
}

func (c *Console) drainTXLocked() bool {
	q := &c.MMIO.queues[txQueueIdx]
	mem := c.MMIO.mem
	notify := false
	for {
		head, ok, err := q.popAvail(mem)
		if err != nil || !ok {
			fmt.Printf("[TX] popAvail err: %w\n", err)
			return notify
		}
		descs, err := q.chain(mem, head)
		if err != nil {
			fmt.Printf("[TX] chain err: %w\n", err)
			return notify
		}
		for _, d := range descs {
			if d.flags&descFlagWrite != 0 || d.len == 0 {
				continue
			}
			if c.out != nil {
				_, _ = c.out.Write(mem[d.addr : d.addr+uint64(d.len)])
			}
		}
		needIRQ, err := q.pushUsed(mem, head, 0)
		if err != nil {
			return notify
		}
		if needIRQ {
			notify = true
		}
	}
}

func (c *Console) drainRXLocked() bool {
	q := &c.MMIO.queues[rxQueueIdx]
	mem := c.MMIO.mem
	notify := false
	for len(c.rx) > 0 {
		head, ok, err := q.popAvail(mem)
		if err != nil || !ok {
			return notify
		}
		descs, err := q.chain(mem, head)
		if err != nil {
			return notify
		}
		var written uint32
		for _, d := range descs {
			if d.flags&descFlagWrite == 0 || d.len == 0 || len(c.rx) == 0 {
				continue
			}
			n := copy(mem[d.addr:d.addr+uint64(d.len)], c.rx)
			c.rx = c.rx[n:]
			written += uint32(n)
		}
		needIRQ, err := q.pushUsed(mem, head, written)
		if err != nil {
			return notify
		}
		if needIRQ {
			notify = true
		}
	}
	return notify
}
