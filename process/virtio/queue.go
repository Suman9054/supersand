package virtio

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sync/atomic"
	"unsafe"
)

const (
	descFlagNext  uint16 = 1
	descFlagWrite uint16 = 2

	availFlagNoInterrupt uint16 = 1

	descSize    = 16
	usedElSize  = 8
	ringHdrSize = 4
)

var (
	errQueueNotReady = errors.New("virtio: queue not ready")
	errOutOfBounds   = errors.New("virtio: guest address out of bounds")
	errBadChain      = errors.New("virtio: invalid descriptor chain")
)

type desc struct {
	addr  uint64
	len   uint32
	flags uint16
	next  uint16
}

type queue struct {
	maxSize   uint16
	size      uint16
	ready     bool
	descAddr  uint64
	availAddr uint64
	usedAddr  uint64
	lastAvail uint16
	usedIdx   uint16
}

func (q *queue) reset() {
	q.size = 0
	q.ready = false
	q.descAddr = 0
	q.availAddr = 0
	q.usedAddr = 0
	q.lastAvail = 0
	q.usedIdx = 0
}

func (q *queue) configured(memLen uint64) bool {
	if !q.ready || q.size == 0 || q.size > q.maxSize {
		return false
	}
	if q.descAddr%16 != 0 || q.availAddr%2 != 0 || q.usedAddr%4 != 0 {
		return false
	}
	descBytes := uint64(q.size) * descSize
	availBytes := ringHdrSize + uint64(q.size)*2
	usedBytes := ringHdrSize + uint64(q.size)*usedElSize
	return inBounds(memLen, q.descAddr, descBytes) &&
		inBounds(memLen, q.availAddr, availBytes) &&
		inBounds(memLen, q.usedAddr, usedBytes)
}

func inBounds(memLen, addr, size uint64) bool {
	if addr > memLen {
		return false
	}
	return size <= memLen-addr
}

func (q *queue) readDesc(mem []byte, idx uint16) (desc, error) {
	if idx >= q.size {
		return desc{}, errBadChain
	}
	off := q.descAddr + uint64(idx)*descSize
	if !inBounds(uint64(len(mem)), off, descSize) {
		return desc{}, errOutOfBounds
	}
	b := mem[off : off+descSize]
	return desc{
		addr:  binary.LittleEndian.Uint64(b[0:8]),
		len:   binary.LittleEndian.Uint32(b[8:12]),
		flags: binary.LittleEndian.Uint16(b[12:14]),
		next:  binary.LittleEndian.Uint16(b[14:16]),
	}, nil
}

func (q *queue) availIdx(mem []byte) (uint16, error) {
	if !inBounds(uint64(len(mem)), q.availAddr, ringHdrSize) {
		return 0, errOutOfBounds
	}
	if q.availAddr%4 == 0 {
		word := atomic.LoadUint32((*uint32)(unsafe.Pointer(&mem[q.availAddr])))
		return uint16(word >> 16), nil
	}
	return binary.LittleEndian.Uint16(mem[q.availAddr+2 : q.availAddr+4]), nil
}

func (q *queue) popAvail(mem []byte) (uint16, bool, error) {
	if !q.configured(uint64(len(mem))) {
		return 0, false, errQueueNotReady
	}
	idx, err := q.availIdx(mem)
	if err != nil {
		return 0, false, err
	}
	if idx == q.lastAvail {
		return 0, false, fmt.Errorf("idx == lastAvail")
	}
	slot := uint64(q.lastAvail % q.size)
	off := q.availAddr + ringHdrSize + slot*2
	if !inBounds(uint64(len(mem)), off, 2) {
		return 0, false, errOutOfBounds
	}
	head := binary.LittleEndian.Uint16(mem[off : off+2])
	if head >= q.size {
		return 0, false, errBadChain
	}
	q.lastAvail++
	return head, true, nil
}

func (q *queue) pushUsed(mem []byte, head uint16, written uint32) (bool, error) {
	if !q.configured(uint64(len(mem))) {
		return false, errQueueNotReady
	}
	slot := uint64(q.usedIdx % q.size)
	elOff := q.usedAddr + ringHdrSize + slot*usedElSize
	if !inBounds(uint64(len(mem)), elOff, usedElSize) {
		return false, errOutOfBounds
	}
	binary.LittleEndian.PutUint32(mem[elOff:elOff+4], uint32(head))
	binary.LittleEndian.PutUint32(mem[elOff+4:elOff+8], written)

	q.usedIdx++
	// Publish used.idx after writing the ring element.
	atomic.StoreUint32((*uint32)(unsafe.Pointer(&mem[q.usedAddr])), uint32(q.usedIdx)<<16)

	availFlags := binary.LittleEndian.Uint16(mem[q.availAddr : q.availAddr+2])
	return availFlags&availFlagNoInterrupt == 0, nil
}

func (q *queue) chain(mem []byte, head uint16) ([]desc, error) {
	var out []desc
	cur := head
	for i := uint16(0); i < q.size; i++ {
		d, err := q.readDesc(mem, cur)
		if err != nil {
			return nil, err
		}
		if !inBounds(uint64(len(mem)), d.addr, uint64(d.len)) {
			return nil, errOutOfBounds
		}
		out = append(out, d)
		if d.flags&descFlagNext == 0 {
			return out, nil
		}
		cur = d.next
	}
	return nil, errBadChain
}
