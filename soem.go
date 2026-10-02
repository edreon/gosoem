package gosoem

/*
#cgo CFLAGS:
#cgo LDFLAGS:
#include <stdlib.h>
#include <string.h>
#include "soem/soem.h"

static uint8 gosoem_fmmu_active(ec_slavet *s, int i) { return s->FMMU[i].FMMUactive; }
static uint8 gosoem_fmmu_type(ec_slavet *s, int i) { return s->FMMU[i].FMMUtype; }
static uint32 gosoem_fmmu_start(ec_slavet *s, int i) { return etohl(s->FMMU[i].LogStart); }
static uint16 gosoem_fmmu_len(ec_slavet *s, int i) { return etohs(s->FMMU[i].LogLength); }
static uint8 gosoem_fmmu_func(ec_slavet *s, int i) {
	switch (i) {
		case 0: return s->FMMU0func;
		case 1: return s->FMMU1func;
		case 2: return s->FMMU2func;
		case 3: return s->FMMU3func;
		default: return 0;
	}
}
*/
import "C"

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"unsafe"
)

var debugEnabled bool

func DebugPrint(format string, v ...interface{}) {
	if debugEnabled {
		log.Printf(format, v...)
	}
}

func SetDebug(enabled bool) {
	debugEnabled = enabled
}

// Debug helpers for cleaner main code
func debugAdapterSearch(name, desc string) {
	DebugPrint("Looking for devices on %s, %s", name, desc)
}

func debugSkipAdapter(reason string, err error) {
	if err != nil {
		DebugPrint("\t- Skip, %s: %v", reason, err)
	} else {
		DebugPrint("\t- Skip, %s", reason)
	}
}

func debugConfigMap(m *Master, retVal C.int) {
	DebugPrint("io map size: %d", retVal)
	group := &m.context.grouplist[0]
	DebugPrint("segments: %d: %d %d %d %d", group.nsegments, group.IOsegment[0], group.IOsegment[1], group.IOsegment[2], group.IOsegment[3])
	DebugPrint("Obytes=%d, Ibytes=%d", group.Obytes, group.Ibytes)
	DebugPrint("IoMap address=%p", &m.ioMap[0])

	for groupIdx := 0; groupIdx < int(EC_MAXGROUP); groupIdx++ {
		group := &m.context.grouplist[groupIdx]
		DebugPrint("Group %d: segments=%d, Obytes=%d, Ibytes=%d outputs=%p inputs=%p",
			groupIdx, group.nsegments, group.Obytes, group.Ibytes, group.outputs, group.inputs)
	}

	for _, slave := range m.Slaves {
		DebugPrint("Slave %s: Obits=%d, Obytes=%d, outputs=%p", slave.Name, slave.ecSlave.Obits, slave.ecSlave.Obytes, slave.ecSlave.outputs)
		DebugPrint("Slave %s: Ibits=%d, Ibytes=%d, inputs=%p", slave.Name, slave.ecSlave.Ibits, slave.ecSlave.Ibytes, slave.ecSlave.inputs)
	}
}

const (
	NONE_STATE   = C.EC_STATE_NONE
	INIT_STATE   = C.EC_STATE_INIT
	PREOP_STATE  = C.EC_STATE_PRE_OP
	BOOT_STATE   = C.EC_STATE_BOOT
	SAFEOP_STATE = C.EC_STATE_SAFE_OP
	OP_STATE     = C.EC_STATE_OPERATIONAL
	STATE_ACK    = C.EC_STATE_ACK
	STATE_ERROR  = C.EC_STATE_ERROR
)
const (
	ECT_REG_WD_DIV              = 0x0400
	ECT_REG_WD_TIME_PDI         = 0x0410
	ECT_REG_WD_TIME_PROCESSDATA = 0x0420
	ECT_REG_SM0                 = 0x0800
	ECT_REG_SM1                 = ECT_REG_SM0 + 0x08
)
const (
	ECT_COEDET_SDO       = 0x01
	ECT_COEDET_SDOINFO   = 0x02
	ECT_COEDET_PDOASSIGN = 0x04
	ECT_COEDET_PDOCONFIG = 0x08
	ECT_COEDET_UPLOAD    = 0x10
	ECT_COEDET_SDOCA     = 0x20
)

const (
	STATIC_SDO_READ_BUFFER_SIZE = 256
)

const (
	EC_MAXSLAVE     = 200
	EC_MAXGROUP     = 1
	EC_MAXEEPBITMAP = 128
	EC_MAXEEPBUF    = EC_MAXEEPBITMAP * 32
	EC_MAXMAPT      = 8
	EC_IOMAPSIZE    = 4096 * 4
)

const (
	MAX_EEPROM_U16_SIZE = 4096 // Max EEPROM size in 16-bit words
)

type Adapter struct {
	Name        string
	Description string
}

// *****************************************************************************
//
// *****************************************************************************
func FindAdapters() ([]Adapter, error) {
	head := C.ec_find_adapters()
	if head == nil {
		return nil, errors.New("no adapters found")
	}
	defer C.ec_free_adapters(head)

	var adapters []Adapter
	for a := head; a != nil; a = a.next {
		name := C.GoString(&a.name[0])
		desc := C.GoString(&a.desc[0])
		adapters = append(adapters, Adapter{
			Name:        name,
			Description: desc,
		})
	}

	return adapters, nil
}

// *****************************************************************************
//
// *****************************************************************************
type Slave struct {
	Name        string
	VendorID    uint32
	ProductCode uint32
	Revision    uint32
	Position    uint16
	settings    *MasterSettings
	ecSlave     *C.ec_slavet
	context     *C.ecx_contextt
	m           *Master
}

type MasterSettings struct {
	SdoReadTimeout  int
	SdoWriteTimeout int
}

type Master struct {
	context            *C.ecx_contextt
	Slaves             []Slave
	settings           MasterSettings
	contextInitialized bool
	ioMap              [EC_IOMAPSIZE]C.uchar
}

// *****************************************************************************
// FindAndInitNew scans network adapters and initializes EtherCAT communication.
// *****************************************************************************
func FindAndInitNew() (*Master, error) {
	adapters, err := FindAdapters()
	if err != nil {
		return nil, fmt.Errorf("finding adapters failed: %v", err)
	}

	//List of adapters that were skipped
	var skippedAdapters []int
	for i, a := range adapters {
		if !isEthernetAdapter(a) {
			skippedAdapters = append(skippedAdapters, i)
			continue
		}

		debugAdapterSearch(a.Name, a.Description)
		master := NewMaster()

		if err := master.Open(a.Name); err != nil {
			debugSkipAdapter("failed to connect to adapter", err)
			master.Close()
			continue
		}

		if err := master.ConfigInit(); err != nil {
			debugSkipAdapter("configInit failed", err)
			master.Close()
			continue
		}

		if len(master.Slaves) == 0 {
			debugSkipAdapter("no slaves found on this adapter", nil)
			master.Close()
			continue
		}

		return master, nil
	}

	// We still have not found slaves on any ethernet adapter, try
	// the skipped adapters
	for i := range skippedAdapters {
		a := adapters[i]

		debugAdapterSearch(a.Name, a.Description)
		master := NewMaster()

		if err := master.Open(a.Name); err != nil {
			debugSkipAdapter("failed to connect to adapter", err)
			master.Close()
			continue
		}

		if err := master.ConfigInit(); err != nil {
			debugSkipAdapter("configInit failed", err)
			master.Close()
			continue
		}

		if len(master.Slaves) == 0 {
			debugSkipAdapter("no slaves found on this adapter", nil)
			master.Close()
			continue
		}

		return master, nil
	}

	return nil, fmt.Errorf("no ethercat interface found")
}

func isEthernetAdapter(a Adapter) bool {
	desc := strings.ToLower(a.Description)
	name := strings.ToLower(a.Name)
	return strings.Contains(desc, "ethernet") ||
		strings.Contains(desc, "gbe") ||
		strings.Contains(name, "gbe") ||
		regexp.MustCompile(`eth[0-9]+`).MatchString(name)
}

// *****************************************************************************
//
// *****************************************************************************
func ALStatusCodeToString(code uint16) string {
	codeStr := C.ec_ALstatuscode2string(C.uint16(code))
	return C.GoString(codeStr)
}

func StateToString(state int) string {
	extra := ""
	if (state & 0xF0) == C.EC_STATE_ERROR {
		extra += " + ERROR"
	} else if (state & 0xF0) == C.EC_STATE_ACK {
		extra += " + ACK"
	}

	switch state & (0x0F) {
	case NONE_STATE:
		return "NONE" + extra
	case INIT_STATE:
		return "INIT" + extra
	case PREOP_STATE:
		return "PRE-OP" + extra
	case BOOT_STATE:
		return "BOOT" + extra
	case SAFEOP_STATE:
		return "SAFE-OP" + extra
	case OP_STATE:
		return "OP" + extra
	default:
		return fmt.Sprintf("UNKNOWN(0x%x)%s", state, extra)
	}
}

// *****************************************************************************
// NewMaster creates a new SOEM master with an allocated ecx_contextt.
// make sure to add "defer m.Close()" right after calling m := NewMaster()
// *****************************************************************************
func NewMaster() *Master {
	m := Master{}
	m.context = (*C.ecx_contextt)(C.malloc(C.size_t(unsafe.Sizeof(C.ecx_contextt{}))))
	if m.context == nil {
		panic("failed to allocate memory for ecx_contextt")
	}
	C.memset(unsafe.Pointer(m.context), 0, C.size_t(unsafe.Sizeof(C.ecx_contextt{})))

	m.settings.SdoReadTimeout = 700000
	m.settings.SdoWriteTimeout = 700000
	m.contextInitialized = false
	return &m
}

// *****************************************************************************
// Open initializes the EtherCAT master on the given interface.
// *****************************************************************************
func (m *Master) Open(iface string) error {
	if m.context == nil {
		return errors.New("failed to allocate memory for ecx_contextt")
	}
	ciface := C.CString(iface)
	defer C.free(unsafe.Pointer(ciface))

	if C.ecx_init(m.context, ciface) == 0 {
		return errors.New("ecx_init failed - could not open interface " + iface)
	}
	m.contextInitialized = true
	return nil
}

// *****************************************************************************
// Close terminates the EtherCAT master.
// *****************************************************************************
func (m *Master) Close() {
	if !m.contextInitialized {
		return
	}
	m.contextInitialized = false
	C.ecx_close(m.context)
	if m.context != nil {
		C.free(unsafe.Pointer(m.context))
		m.context = nil
	}
}

// *****************************************************************************
//
// *****************************************************************************
func (m *Master) checkContextInitialized() error {
	if !m.contextInitialized {
		return errors.New("SOEM Network interface is not initialized or has been closed. Call master.open() first")
	}
	return nil
}

// *****************************************************************************
//
// *****************************************************************************
func (m *Master) getSlave(posIdx int) (*C.ec_slavet, error) {
	if err := m.checkContextInitialized(); err != nil {
		return nil, err
	}
	if posIdx < 0 || posIdx >= int(m.context.slavecount) {
		return nil, errors.New("requested slave device is not available")
	}

	slave := &(m.context.slavelist[posIdx+1])
	if unsafe.Pointer(slave) == nil {
		return nil, errors.New("failed to get slave")
	}
	return slave, nil
}

// *****************************************************************************
// ConfigInit performs configuration scan of connected EtherCAT slaves.
// *****************************************************************************
func (m *Master) ConfigInit() error {
	if err := m.checkContextInitialized(); err != nil {
		return err
	}
	if C.ecx_config_init(m.context) == 0 {
		return errors.New("ecx_config_init failed")
	}

	// Read number of slaves from context
	count := int(m.context.slavecount)
	m.Slaves = make([]Slave, 0, count)

	for i := 0; i < count; i++ {
		slave, err := m.getSlave(i)
		if err != nil {
			return err
		}

		name := C.GoString(&slave.name[0])

		s := Slave{
			Name:        name,
			VendorID:    uint32(slave.eep_man),
			ProductCode: uint32(slave.eep_id),
			Revision:    uint32(slave.eep_rev),
			Position:    uint16(i + 1),
			settings:    &m.settings,
			ecSlave:     slave,
			context:     m.context,
			m:           m,
		}
		m.Slaves = append(m.Slaves, s)
	}

	return nil
}

// *****************************************************************************
//
// *****************************************************************************
func (m *Master) ConfigMap() error {
	if err := m.checkContextInitialized(); err != nil {
		return err
	}

	retVal := C.ecx_config_map_group(m.context, unsafe.Pointer(&m.ioMap[0]), 0)
	debugConfigMap(m, retVal)

	return nil
}

// *****************************************************************************
// Locate DC slaves, measure propagation delays.
//
// Returns:
//
// bool: if slaves are found with DC
// *****************************************************************************
func (m *Master) ConfigDC() (bool, error) {
	if err := m.checkContextInitialized(); err != nil {
		return false, err
	}

	if C.ecx_configdc(m.context) == 0 {
		return false, nil
	}
	return true, nil
}

// *****************************************************************************
// Write all slaves state.
//
// The function does not check if the actual state is changed.
//
// Returns:
//
//	int: Working counter or EC_NOFRAME
//
// *****************************************************************************
func (m *Master) WriteState(state int) (int, error) {
	if err := m.checkContextInitialized(); err != nil {
		return 0, err
	}

	//Write to index=0, to write to all slaves
	m.context.slavelist[0].state = C.uint16(state)
	wkc := C.ecx_writestate(m.context, 0)

	return int(wkc), nil
}

// *****************************************************************************
// Read all slaves states.
//
// Returns:
//
//	int: lowest state found
//
// *****************************************************************************
func (m *Master) ReadState() (int, error) {
	if err := m.checkContextInitialized(); err != nil {
		return 0, err
	}

	// Read the state of all slaves
	lowestState := C.ecx_readstate(m.context)

	return int(lowestState), nil
}

// *****************************************************************************
// Check actual slave state.
//
// This is a blocking function.
// To refresh the state of all slaves ReadState() should be called
//
// Args:
//
//	expectedState (int): Requested state
//	timeoutUsec (int): Timeout value in usec
//
// Returns:
//
//	int: Requested state, or found state after timeout
//
// *****************************************************************************
func (m *Master) CheckState(expectedState int, timeoutUsec int) (int, error) {
	if err := m.checkContextInitialized(); err != nil {
		return 0, err
	}

	// Check the state of all slaves
	// Warning: If this is used for slave 0 (=all slaves), the state of all slaves is read
	// by an bitwise OR operation. The returned value is also the bitwise OR state of all
	// slaves. This has some implications for the BOOT state. The Boot state representation
	// collides with INIT | PRE_OP so this function cannot be used for slave = 0 and
	// reqstate = EC_STATE_BOOT and also, if the returned state is BOOT, some
	// slaves might actually be in INIT and PRE_OP and not in BOOT.
	state := C.ecx_statecheck(m.context, 0, C.uint16(expectedState), C.int(timeoutUsec))

	return int(state), nil
}

// *****************************************************************************
// Transmit processdata to slaves.
//
// Uses LRW, or LRD/LWR if LRW is not allowed (blockLRW).
// Both the input and output processdata are transmitted.
// The outputs with the actual data, the inputs have a placeholder.
// The inputs are gathered with the receive processdata function.
// In contrast to the base LRW function this function is non-blocking.
// If the processdata does not fit in one datagram, multiple are used.
// In order to recombine the slave response, a stack is used
// Args:
//
//	None
//
// Returns:
//
//	int: >0 if processdata is transmitted, might only by 0 if config map is not configured properly
//
// *****************************************************************************
func (m *Master) SendProcessdata() int {
	if err := m.checkContextInitialized(); err != nil {
		return 0
	}
	wkc := C.ecx_send_processdata(m.context)
	return int(wkc)
}

// *****************************************************************************
// Receive processdata from slaves
// Second part from send_processdata().
// Received datagrams are recombined with the processdata with help from the stack.
// If a datagram contains input processdata it copies it to the processdata structure
// Args:
//
//	timeoutUsec (int): Timeout in us.
//
// Returns
//
//	int: Working Counter
//
// *****************************************************************************
func (m *Master) ReceiveProcessdata(timeoutUsec int) int {
	if err := m.checkContextInitialized(); err != nil {
		return 0
	}
	wkc := C.ecx_receive_processdata(m.context, C.int(timeoutUsec))
	return int(wkc)
}

func (m *Master) SendAndReceiveProcessdata(timeoutUsec int) int {
	if err := m.checkContextInitialized(); err != nil {
		return 0
	}
	_ = C.ecx_send_processdata(m.context)
	wkc := C.ecx_receive_processdata(m.context, C.int(timeoutUsec))
	return int(wkc)
}

// *****************************************************************************
//
// *****************************************************************************
func (m *Master) GetExpectedWKC() int {
	if err := m.checkContextInitialized(); err != nil {
		return 0
	}

	group := &m.context.grouplist[0]
	if m.context.slavecount <= 0 {
		return 0
	}

	totalExpectedWKC := 0
	dgStart := uint32(group.logstartaddr)

	// Per your rule: each non-zero IOsegment entry is a datagram.
	for d := 0; d < int(C.EC_MAXIOSEGMENTS); d++ {
		segLen := uint32(group.IOsegment[d])
		if segLen == 0 {
			continue
		}

		// Use inclusive end address to match observed wire-level behavior
		// where an FMMU starting exactly at the segment boundary is counted
		// in that datagram.
		dgEnd := dgStart + segLen
		dgWKC := 0

		// SOEM slave list is 1-based.
		for si := 1; si <= int(m.context.slavecount); si++ {
			sl := &m.context.slavelist[si]

			hasRead := false
			hasWrite := false

			for f := 0; f < int(C.EC_MAXFMMU); f++ {
				fActive := C.gosoem_fmmu_active(sl, C.int(f))
				fLen := C.gosoem_fmmu_len(sl, C.int(f))
				if fActive == 0 || fLen == 0 {
					continue
				}

				fStart := uint32(C.gosoem_fmmu_start(sl, C.int(f)))
				fEnd := fStart + uint32(fLen)

				// Overlap test with inclusive boundaries.
				if fEnd <= dgStart || fStart >= dgEnd {
					continue
				}

				// Read/write classification:
				// - FMMUtype: 1=input(read), 2=output(write)
				// - FMMUfunc: 2=input(read), 1=output(write)
				// Use either source to make classification robust.
				fType := C.gosoem_fmmu_type(sl, C.int(f))
				fFunc := C.gosoem_fmmu_func(sl, C.int(f))
				isRead := (fType == 1) || (fFunc == 2)
				isWrite := (fType == 2) || (fFunc == 1)

				if isRead {
					hasRead = true
				}
				if isWrite {
					hasWrite = true
				}

				if hasRead && hasWrite {
					break
				}
			}

			if hasRead && hasWrite {
				dgWKC += 3
			} else if hasWrite {
				dgWKC += 2
			} else if hasRead {
				dgWKC += 1
			}
		}

		totalExpectedWKC += dgWKC
		dgStart = dgEnd
	}

	return totalExpectedWKC
}

// *****************************************************************************
//
// *****************************************************************************
func (m *Master) GetInput() ([]byte, error) {
	if err := m.checkContextInitialized(); err != nil {
		return nil, err
	}
	group := &m.context.grouplist[0]
	// SOEM slave list is 1-based; index 0 is reserved for master
	if m.context.slavecount < 1 {
		return nil, errors.New("no slaves found")
	}
	slave := m.context.slavelist[0]
	if slave.inputs == nil {
		return nil, errors.New("slave inputs pointer is nil")
	}
	return C.GoBytes(unsafe.Pointer(slave.inputs), C.int(group.Ibytes)), nil
}

// *****************************************************************************
//
// *****************************************************************************
func (m *Master) PrintInputsRaw() error {
	if err := m.checkContextInitialized(); err != nil {
		return err
	}
	group := &m.context.grouplist[0]
	if m.context.slavelist[0].inputs == nil {
		return errors.New("group inputs pointer is nil")
	}
	size := int(group.Ibytes)

	fmt.Printf(" I:")
	for j := 0; j < size; j++ {
		b := *(*uint8)(unsafe.Pointer(uintptr(unsafe.Pointer(m.context.slavelist[0].inputs)) + uintptr(j)))
		fmt.Printf(" %02x", b)
	}
	fmt.Println()
	return nil
}

// *****************************************************************************
// GetInput retrieves the input data from the slave.
// *****************************************************************************
func (s *Slave) GetInput() ([]byte, error) {
	if s.context == nil {
		return nil, errors.New("slave context is not assigned")
	}
	if err := s.m.checkContextInitialized(); err != nil {
		return nil, err
	}

	numBytes := int(s.ecSlave.Ibytes)
	if numBytes == 0 && s.ecSlave.Ibits > 0 {
		numBytes = 1
	}

	if numBytes == 0 {
		return nil, nil
	}
	if s.ecSlave.inputs == nil {
		return nil, errors.New("slave inputs pointer is nil")
	}

	result := make([]byte, numBytes)
	src := unsafe.Slice((*byte)(unsafe.Pointer(s.ecSlave.inputs)), numBytes)
	copy(result, src)

	return result, nil
}

// *****************************************************************************
//
// *****************************************************************************
func (s *Slave) SetOutput(data []byte) error {
	if s.context == nil {
		return errors.New("slave context is not assigned")
	}
	if err := s.m.checkContextInitialized(); err != nil {
		return err
	}
	if s.ecSlave.outputs == nil {
		return errors.New("slave outputs pointer is nil")
	}
	if len(data) == 0 {
		return nil
	}
	numBytes := int(s.ecSlave.Obytes)
	if numBytes > len(data) {
		numBytes = len(data)
	}
	dst := unsafe.Slice((*byte)(unsafe.Pointer(s.ecSlave.outputs)), numBytes)
	copy(dst, data[:numBytes])

	return nil
}

// *****************************************************************************
//
// *****************************************************************************
func (s *Slave) GetOutput() ([]byte, error) {
	if s.context == nil {
		return nil, errors.New("slave context is not assigned")
	}
	if err := s.m.checkContextInitialized(); err != nil {
		return nil, err
	}

	numBytes := int(s.ecSlave.Obytes)
	if numBytes == 0 && s.ecSlave.Obits > 0 {
		numBytes = 1
	}
	if s.ecSlave.outputs == nil {
		return nil, errors.New("slave outputs pointer is nil")
	}

	result := make([]byte, numBytes)
	src := unsafe.Slice((*byte)(unsafe.Pointer(s.ecSlave.outputs)), numBytes)
	copy(result, src)

	return result, nil
}

// *****************************************************************************
// SDO Read (optional parameters of WithSdoReadExpectedSize(x), WithSdoReadTimeout(x))
// *****************************************************************************
type SdoReadOption func(*sdoReadOptions)

type sdoReadOptions struct {
	expectedSize int
	timeoutUsec  int
}

func WithSdoReadExpectedSize(size int) SdoReadOption {
	return func(opts *sdoReadOptions) {
		opts.expectedSize = size
	}
}

func WithSdoReadTimeout(timeout int) SdoReadOption {
	return func(opts *sdoReadOptions) {
		opts.timeoutUsec = timeout
	}
}

func (s *Slave) SdoRead(index uint16, subIndex uint8, completeAccess bool, opts ...SdoReadOption) ([]byte, error) {
	if s.context == nil {
		return nil, errors.New("slave context is not assigned")
	}
	if err := s.m.checkContextInitialized(); err != nil {
		return nil, err
	}

	// Set defaults
	options := sdoReadOptions{
		expectedSize: STATIC_SDO_READ_BUFFER_SIZE,
		timeoutUsec:  s.settings.SdoReadTimeout,
	}
	for _, opt := range opts {
		opt(&options)
	}
	if options.expectedSize == 0 {
		options.expectedSize = STATIC_SDO_READ_BUFFER_SIZE
	}

	buf := make([]byte, options.expectedSize)

	cCompleteAccess := C.boolean(C.FALSE)
	if completeAccess {
		cCompleteAccess = C.boolean(C.TRUE)
	}

	sizeInOut := C.int(len(buf))

	sdoWKC := C.ecx_SDOread(
		s.context,
		C.uint16(s.Position),
		C.uint16(index),
		C.uint8(subIndex),
		cCompleteAccess,
		&sizeInOut,
		unsafe.Pointer(&buf[0]),
		C.int(options.timeoutUsec),
	)

	//_ = sdoWKC
	if sdoWKC <= 0 {
		errStr := strings.TrimSpace(C.GoString(C.ecx_elist2string(s.context)))
		if errStr != "" {
			return nil, fmt.Errorf("SDO read failed (WKC=%d): %s", int(sdoWKC), errStr)
		}
		return nil, fmt.Errorf("SDO read failed (WKC=%d): slave at pos %d did not respond", int(sdoWKC), s.Position)
	}

	//Prepare result using the sizeInOut value returned by the SDO read
	result := make([]byte, sizeInOut)
	copy(result, buf[:sizeInOut])

	return result, nil
}

// *****************************************************************************
// SDO Write (optional parameters of expected WithSodWriteTimeout(x))
// *****************************************************************************
type SdoWriteOption func(*sdoWriteOptions)
type sdoWriteOptions struct {
	timeoutUsec int
}

func WithSdoWriteTimeout(timeout int) SdoWriteOption {
	return func(opts *sdoWriteOptions) {
		opts.timeoutUsec = timeout
	}
}

func (s *Slave) SdoWrite(index uint16, subIndex uint8, data []byte, completeAccess bool, opts ...SdoWriteOption) error {
	if s.context == nil {
		return errors.New("slave context is not assigned")
	}
	if err := s.m.checkContextInitialized(); err != nil {
		return err
	}
	if s.ecSlave.outputs == nil {
		return errors.New("slave outputs pointer is nil")
	}
	size := len(data)
	if size == 0 {
		return nil
	}

	//Set defaults
	options := sdoWriteOptions{
		timeoutUsec: s.settings.SdoWriteTimeout,
	}
	for _, opt := range opts {
		opt(&options)
	}

	cCompleteAccess := C.boolean(C.FALSE)
	if completeAccess {
		cCompleteAccess = C.boolean(C.TRUE)
	}

	sdoWKC := C.ecx_SDOwrite(
		s.context,
		C.uint16(s.Position),
		C.uint16(index),
		C.uint8(subIndex),
		cCompleteAccess,
		C.int(size),
		unsafe.Pointer(&data[0]),
		C.int(options.timeoutUsec),
	)

	if sdoWKC == 0 {
		errStr := strings.TrimSpace(C.GoString(C.ecx_elist2string(s.context)))
		if errStr != "" {
			return fmt.Errorf("SDO write failed (WKC=%d): %s", int(sdoWKC), errStr)
		}
		return fmt.Errorf("SDO write failed (WKC=%d): slave at pos %d did not respond", int(sdoWKC), s.Position)
	}
	return nil
}

// *****************************************************************************
// Write given data to device using FoE
//
// Args:
//
//	filename (string): name of the target file
//	password (int): password for the target file, accepted range: 0 to 2^32 - 1
//	data (bytes): data
//	timeout (int): Timeout value in us
//
// *****************************************************************************
func (s *Slave) FoeWrite(filename string, password uint32, data []byte, timeout int) error {
	if s.context == nil {
		return errors.New("slave context is not assigned")
	}
	if err := s.m.checkContextInitialized(); err != nil {
		return err
	}

	size := len(data)
	if size == 0 {
		return nil
	}

	cFilename := C.CString(filename)
	defer C.free(unsafe.Pointer(cFilename))

	foeWKC := C.ecx_FOEwrite(
		s.context,
		C.uint16(s.Position),
		cFilename,
		C.uint32(password),
		C.int(size),
		unsafe.Pointer(&data[0]),
		C.int(timeout),
	)

	if foeWKC <= 0 {
		return errors.New("foe write failed")
	}
	return nil
}

// *****************************************************************************
// Read given filename from device using FoE
//
// Args:
//
//	filename (string): name of the target file
//	password (int): password for target file
//	size (int): maximum file size
//	timeout (int): Timeout value in us
//
// *****************************************************************************
func (s *Slave) FoeRead(filename string, password uint32, maxSize int, timeout int) ([]byte, int, error) {
	if s.context == nil {
		return nil, 0, errors.New("slave context is not assigned")
	}
	if err := s.m.checkContextInitialized(); err != nil {
		return nil, 0, err
	}

	cFilename := C.CString(filename)
	defer C.free(unsafe.Pointer(cFilename))

	buf := make([]byte, maxSize)
	sizeInOut := C.int(len(buf))

	foeWKC := C.ecx_FOEread(
		s.context,
		C.uint16(s.Position),
		cFilename,
		C.uint32(password),
		&sizeInOut,
		unsafe.Pointer(&buf[0]),
		C.int(timeout),
	)

	if foeWKC <= 0 {
		return nil, 0, errors.New("FoE read failed")
	}
	return buf, int(sizeInOut), nil
}

// *****************************************************************************
// Write a state.
//
// The function does not check if the actual state is changed.
//
// Returns:
//
//	int: Working counter or EC_NOFRAME
//
// *****************************************************************************
func (s *Slave) WriteState(state int) (int, error) {
	if s.context == nil {
		return 0, errors.New("slave context is not assigned")
	}
	if err := s.m.checkContextInitialized(); err != nil {
		return 0, err
	}

	s.ecSlave.state = C.uint16(state)
	wkc := C.ecx_writestate(s.context, C.uint16(s.Position))
	return int(wkc), nil
}

// *****************************************************************************
// Check actual slave state.
//
// This is a blocking function.
//
// Args:
//
//	expectedState (int): Requested state
//	timeoutUsec (int): Timeout value in us
//
// Returns:
//
//	int: Requested state, or found state after timeout
//
// *****************************************************************************
func (s *Slave) CheckState(expectedState int, timeoutUsec int) (int, error) {
	if s.context == nil {
		return 0, errors.New("slave context is not assigned")
	}
	if err := s.m.checkContextInitialized(); err != nil {
		return 0, err
	}
	state := C.ecx_statecheck(s.context, C.uint16(s.Position), C.uint16(expectedState), C.int(timeoutUsec))

	return int(state), nil
}

// *****************************************************************************
// GetState retrieves the current state of the slave.
//
// Returns:
//
//	int: current state
//	error: nil if success
//
// *****************************************************************************
func (s *Slave) GetState() (int, error) {
	if s.context == nil {
		return 0, errors.New("slave context is not assigned")
	}
	if err := s.m.checkContextInitialized(); err != nil {
		return 0, err
	}
	return int(s.ecSlave.state), nil
}

func (s *Slave) GetIsLost() (bool, error) {
	if s.context == nil {
		return false, errors.New("slave context is not assigned")
	}
	if err := s.m.checkContextInitialized(); err != nil {
		return false, err
	}
	if s.ecSlave.islost == C.FALSE {
		return false, nil
	} else {
		return true, nil
	}
}

func (s *Slave) SetIsLost(lost bool) error {
	if s.context == nil {
		return errors.New("slave context is not assigned")
	}
	if err := s.m.checkContextInitialized(); err != nil {
		return err
	}
	if lost {
		s.ecSlave.islost = C.TRUE
		s.ecSlave.mbxhandlerstate = C.ECT_MBXH_LOST
	} else {
		s.ecSlave.islost = C.FALSE
	}
	return nil
}

func (s *Slave) GetALStatusCode() (uint16, error) {
	if s.context == nil {
		return 0, errors.New("slave context is not assigned")
	}
	if err := s.m.checkContextInitialized(); err != nil {
		return 0, err
	}
	return uint16(s.ecSlave.ALstatuscode), nil
}

// *****************************************************************************
// Read n words from EEPROM
//
// Default timeout: 20000 us
//
// Args:
//
//	u16AlignedAddress (int): EEPROM word address to read from
//	nWords (int): number of u16 words to read
//	WithReadEepromTimeout(timeoutUsec int):  optional default 20000
//
// Returns:
//
//	bytes: EEPROM data
//
// *****************************************************************************
type ReadEepromOption func(*ReadEepromOptions)

type ReadEepromOptions struct {
	perWordTimeoutUsec int
}

func WithReadEepromPerWordTimeout(timeoutUsec int) ReadEepromOption {
	return func(opts *ReadEepromOptions) {
		opts.perWordTimeoutUsec = timeoutUsec
	}
}

func (s *Slave) ReadEeprom(u16AlignedAddress int, nWords int, opts ...ReadEepromOption) ([]byte, error) {
	if s.context == nil {
		return nil, errors.New("slave context is not assigned")
	}
	if err := s.m.checkContextInitialized(); err != nil {
		return nil, err
	}
	if u16AlignedAddress%2 != 0 {
		return nil, fmt.Errorf("eeprom address 0x%x must be 16-bit aligned", u16AlignedAddress)
	}

	// Set defaults
	options := ReadEepromOptions{
		perWordTimeoutUsec: C.EC_TIMEOUTEEP,
	}
	for _, opt := range opts {
		opt(&options)
	}

	eectl := s.ecSlave.eep_pdi
	configadr := s.ecSlave.configadr
	incr := 2
	if s.ecSlave.eep_8byte != 0 {
		incr = 4
	}

	// set eeprom control to master from pdi
	C.ecx_eeprom2master(s.context, C.uint16(s.Position))

	addr := u16AlignedAddress
	endAddr := u16AlignedAddress + nWords
	if endAddr > (MAX_EEPROM_U16_SIZE) {
		endAddr = (MAX_EEPROM_U16_SIZE)
	}

	var result []byte
	valBuf := make([]byte, 8)
	for addr < endAddr {
		edat := C.ecx_readeepromFP(s.context, configadr, C.uint16(addr), C.int(options.perWordTimeoutUsec))
		binary.LittleEndian.PutUint64(valBuf, uint64(edat))
		result = append(result, valBuf[:incr*2]...)
		addr += incr
	}

	//if eeprom control was previously pdi then restore
	if eectl != 0 {
		C.ecx_eeprom2pdi(s.context, C.uint16(s.Position))
	}
	return result, nil
}

// *****************************************************************************
// Write n words to EEPROM
//
// Default timeout: 20000 us
//
// Args:
//
//	u16AlignedAddress (int): EEPROM word address to write to
//	data ([]byte): data to write, must be even number of bytes, max size is 4096 bytes
//	WithWriteEepromPerWordTimeout(timeoutUsec int):  optional default 20000
//
// Returns:
//
//	error: nil if success
//
// *****************************************************************************
type WriteEepromOption func(*WriteEepromOptions)

type WriteEepromOptions struct {
	perWordTimeoutUsec int
}

func WithWriteEepromPerWordTimeout(timeoutUsec int) WriteEepromOption {
	return func(opts *WriteEepromOptions) {
		opts.perWordTimeoutUsec = timeoutUsec
	}
}

func (s *Slave) WriteEeprom(u16AlignedAddress int, data []byte, opts ...WriteEepromOption) error {
	if s.context == nil {
		return errors.New("slave context is not assigned")
	}
	if err := s.m.checkContextInitialized(); err != nil {
		return err
	}
	if u16AlignedAddress%2 != 0 {
		return fmt.Errorf("eeprom address 0x%x must be 16-bit aligned", u16AlignedAddress)
	}
	if len(data) == 0 {
		return nil
	}
	if len(data)%2 != 0 {
		return fmt.Errorf("eeprom data length %d must be even number of bytes", len(data))
	}
	if len(data) > (MAX_EEPROM_U16_SIZE * 2) {
		return fmt.Errorf("eeprom data length %d exceeds max size of %d bytes", len(data), MAX_EEPROM_U16_SIZE*2)
	}

	// Set defaults
	options := WriteEepromOptions{
		perWordTimeoutUsec: C.EC_TIMEOUTEEP,
	}
	for _, opt := range opts {
		opt(&options)
	}

	eectl := s.ecSlave.eep_pdi
	configadr := s.ecSlave.configadr

	// set eeprom control to master from pdi
	C.ecx_eeprom2master(s.context, C.uint16(s.Position))

	u16Addr := u16AlignedAddress
	endU16Addr := u16AlignedAddress + (len(data) / 2)
	if endU16Addr > (MAX_EEPROM_U16_SIZE) {
		endU16Addr = (MAX_EEPROM_U16_SIZE)
	}

	for u16Addr < endU16Addr {
		val := uint16(binary.LittleEndian.Uint16(data[(u16Addr-u16AlignedAddress)*2:]))
		ret := C.ecx_writeeepromFP(s.context, configadr, C.uint16(u16Addr), C.uint16(val), C.int(options.perWordTimeoutUsec))
		if ret == 0 {
			return fmt.Errorf("failed to write eeprom at address 0x%x", u16Addr)
		}
		u16Addr += 1
	}

	//if eeprom control was previously pdi then restore
	if eectl != 0 {
		C.ecx_eeprom2pdi(s.context, C.uint16(s.Position))
	}
	return nil
}

// *****************************************************************************
//
// *****************************************************************************
func (s *Slave) Recover(timeout int) (bool, error) {
	if s.context == nil {
		return false, errors.New("slave context is not assigned")
	}
	if err := s.m.checkContextInitialized(); err != nil {
		return false, err
	}
	ret := C.ecx_recover_slave(s.context, C.uint16(s.Position), C.int(timeout))
	if ret == 0 {
		return false, nil
	}
	return true, nil
}

// *****************************************************************************
//
// *****************************************************************************
func (s *Slave) Reconfig(timeout int) (int, error) {
	if s.context == nil {
		return 0, errors.New("slave context is not assigned")
	}
	if err := s.m.checkContextInitialized(); err != nil {
		return 0, err
	}

	ret := C.ecx_reconfig_slave(s.context, C.uint16(s.Position), C.int(timeout))

	return int(ret), nil
}

// *****************************************************************************
//
// *****************************************************************************
func (s *Slave) ClearErrorQueue() {
	if s.context == nil {
		return
	}
	var err C.ec_errort
	for C.ecx_poperror(s.context, &err) != 0 {
		// drain until empty
	}
}
