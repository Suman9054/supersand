package virtio

import (
	"encoding/binary"
	"sync"
)

const (
	mmioMagic   uint32 = 0x74726976 // "virt"
	mmioVersion uint32 = 2
	mmioVendor  uint32 = 0x52505553 // "SUPR"

	// VirtIO-MMIO v2 register offsets.
	regMagicValue        = 0x000
	regVersion           = 0x004
	regDeviceID          = 0x008
	regVendorID          = 0x00C
	regDeviceFeatures    = 0x010
	regDeviceFeaturesSel = 0x014
	regDriverFeatures    = 0x020
	regDriverFeaturesSel = 0x024
	regQueueSel          = 0x030
	regQueueNumMax       = 0x034
	regQueueNum          = 0x038
	regQueueReady        = 0x044
	regQueueNotify       = 0x050
	regInterruptStatus   = 0x060
	regInterruptACK      = 0x064
	regStatus            = 0x070
	regQueueDescLow      = 0x080
	regQueueDescHigh     = 0x084
	regQueueAvailLow     = 0x088
	regQueueAvailHigh    = 0x08C
	regQueueUsedLow      = 0x090
	regQueueUsedHigh     = 0x094
	regConfigGeneration  = 0x0FC

	statusAcknowledge = 1
	statusDriver      = 2
	statusDriverOK    = 4
	statusFeaturesOK  = 8

	irqUsedBuffer uint32 = 1

	featureVersion1 uint64 = 1 << 32
)

// MMIO implements the VirtIO-MMIO v2 register interface for a device.
type MMIO struct {
	mu                sync.Mutex
	deviceID          uint32
	deviceFeatures    uint64
	driverFeatures    uint64
	deviceFeaturesSel uint32
	driverFeaturesSel uint32
	queueSel          uint32
	status            uint32
	interruptStatus   uint32
	queues            []queue
	mem               []byte
	onNotify          func(qIdx int) (usedIRQ bool)
	onIRQ             func(assert bool)
}

func newMMIO(deviceID uint32, features uint64, queueSizes []uint16, mem []byte, onIRQ func(bool)) *MMIO {
	queues := make([]queue, len(queueSizes))
	for i, sz := range queueSizes {
		queues[i] = queue{maxSize: sz}
	}
	return &MMIO{
		deviceID:       deviceID,
		deviceFeatures: features | featureVersion1,
		queues:         queues,
		mem:            mem,
		onIRQ:          onIRQ,
	}
}

// Read handles a guest MMIO read at offset relative to the device base.
func (m *MMIO) Read(offset uint64, dst []byte) {
	if len(dst) != 4 {
		for i := range dst {
			dst[i] = 0
		}
		return
	}
	m.mu.Lock()
	var val uint32
	switch offset {
	case regMagicValue:
		val = mmioMagic
	case regVersion:
		val = mmioVersion
	case regDeviceID:
		val = m.deviceID
	case regVendorID:
		val = mmioVendor
	case regDeviceFeatures:
		if m.deviceFeaturesSel == 0 {
			val = uint32(m.deviceFeatures)
		} else if m.deviceFeaturesSel == 1 {
			val = uint32(m.deviceFeatures >> 32)
		}
	case regQueueNumMax:
		if m.validQueueSel() {
			val = uint32(m.queues[m.queueSel].maxSize)
		}
	case regQueueReady:
		if m.validQueueSel() && m.queues[m.queueSel].ready {
			val = 1
		}
	case regInterruptStatus:
		val = m.interruptStatus
	case regStatus:
		val = m.status
	case regConfigGeneration:
		val = 0
	}
	m.mu.Unlock()
	binary.LittleEndian.PutUint32(dst, val)
}

// Write handles a guest MMIO write at offset relative to the device base.
func (m *MMIO) Write(offset uint64, src []byte) {
	if len(src) != 4 {
		return
	}
	val := binary.LittleEndian.Uint32(src)

	var (
		callIRQ bool
		irqVal  bool
	)

	m.mu.Lock()
	switch offset {
	case regDeviceFeaturesSel:
		m.deviceFeaturesSel = val
	case regDriverFeatures:
		if m.driverFeaturesSel == 0 {
			m.driverFeatures = (m.driverFeatures & 0xFFFFFFFF00000000) | uint64(val)
		} else if m.driverFeaturesSel == 1 {
			m.driverFeatures = (m.driverFeatures & 0x00000000FFFFFFFF) | (uint64(val) << 32)
		}
	case regDriverFeaturesSel:
		m.driverFeaturesSel = val
	case regQueueSel:
		m.queueSel = val
	case regQueueNum:
		if m.validQueueSel() && val > 0 && val <= uint32(m.queues[m.queueSel].maxSize) && val&(val-1) == 0 {
			m.queues[m.queueSel].size = uint16(val)
		}
	case regQueueReady:
		if m.validQueueSel() {
			m.queues[m.queueSel].ready = val == 1
		}
	case regQueueNotify:
		if int(val) < len(m.queues) && m.status&statusDriverOK != 0 && m.onNotify != nil {
			if m.onNotify(int(val)) {
				m.interruptStatus |= irqUsedBuffer
				callIRQ = true
				irqVal = true
			}
		}
	case regInterruptACK:
		prev := m.interruptStatus
		m.interruptStatus &^= val
		if prev != 0 && m.interruptStatus == 0 {
			callIRQ = true
			irqVal = false
		}
	case regStatus:
		if val == 0 {
			prevIRQ := m.interruptStatus != 0
			m.resetLocked()
			if prevIRQ {
				callIRQ = true
				irqVal = false
			}
		} else {
			if val&statusFeaturesOK != 0 && m.driverFeatures&^m.deviceFeatures != 0 {
				val &^= statusFeaturesOK
			}
			m.status = val
		}
	case regQueueDescLow:
		if m.validQueueSel() {
			q := &m.queues[m.queueSel]
			q.descAddr = (q.descAddr & 0xFFFFFFFF00000000) | uint64(val)
		}
	case regQueueDescHigh:
		if m.validQueueSel() {
			q := &m.queues[m.queueSel]
			q.descAddr = (q.descAddr & 0x00000000FFFFFFFF) | (uint64(val) << 32)
		}
	case regQueueAvailLow:
		if m.validQueueSel() {
			q := &m.queues[m.queueSel]
			q.availAddr = (q.availAddr & 0xFFFFFFFF00000000) | uint64(val)
		}
	case regQueueAvailHigh:
		if m.validQueueSel() {
			q := &m.queues[m.queueSel]
			q.availAddr = (q.availAddr & 0x00000000FFFFFFFF) | (uint64(val) << 32)
		}
	case regQueueUsedLow:
		if m.validQueueSel() {
			q := &m.queues[m.queueSel]
			q.usedAddr = (q.usedAddr & 0xFFFFFFFF00000000) | uint64(val)
		}
	case regQueueUsedHigh:
		if m.validQueueSel() {
			q := &m.queues[m.queueSel]
			q.usedAddr = (q.usedAddr & 0x00000000FFFFFFFF) | (uint64(val) << 32)
		}
	}
	m.mu.Unlock()

	if callIRQ && m.onIRQ != nil {
		m.onIRQ(irqVal)
	}
}

func (m *MMIO) validQueueSel() bool {
	return int(m.queueSel) < len(m.queues)
}

func (m *MMIO) resetLocked() {
	m.driverFeatures = 0
	m.deviceFeaturesSel = 0
	m.driverFeaturesSel = 0
	m.queueSel = 0
	m.status = 0
	m.interruptStatus = 0
	for i := range m.queues {
		m.queues[i].reset()
	}
}
