package delta

import (
	"fmt"
	"time"
)

// Delta read/write limits per request (Delta DVP spec).
const (
	MaxReadRegisters  = 18
	MaxWriteRegisters = 16
	MaxReadDwords     = 9
	MaxWriteDwords    = 8
	MaxCoilsPerReq    = 255
)

// DeltaPLC is the high-level client for Delta DVP PLCs.
type DeltaPLC struct {
	protocol Protocol
	config   DeltaPLCConfig
	open     func() error
	close    func() error
	isOpen   func() bool
}

// SlaveIDResponse holds the result of Report Slave ID (function 0x11).
type SlaveIDResponse struct {
	SlaveID   byte
	RunStatus byte
	Data      []byte
}

// NewDeltaPLCASCII returns a DeltaPLC using Modbus ASCII over the given serial config.
func NewDeltaPLCASCII(cfg SerialConfig, unitID byte) (*DeltaPLC, error) {
	if cfg.BaudRate == 0 {
		cfg.BaudRate = 9600
	}
	if cfg.DataBits == 0 {
		cfg.DataBits = 7
	}
	if cfg.Parity == "" {
		cfg.Parity = "E"
	}
	if cfg.StopBits == 0 {
		cfg.StopBits = 1
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = time.Second
	}
	trans := NewSerialTransport(cfg, SerialModeASCII)
	proto := NewASCIIProtocol(trans, unitID)
	plc := &DeltaPLC{
		protocol: proto,
		config:   DeltaPLCConfig{UnitID: unitID},
		open:     trans.Open,
		close:    trans.Close,
		isOpen:   func() bool { return trans.port != nil },
	}
	return plc, nil
}

// NewDeltaPLCRTU returns a DeltaPLC using Modbus RTU over the given serial config.
func NewDeltaPLCRTU(cfg SerialConfig, unitID byte) (*DeltaPLC, error) {
	if cfg.BaudRate == 0 {
		cfg.BaudRate = 9600
	}
	if cfg.DataBits == 0 {
		cfg.DataBits = 8
	}
	if cfg.Parity == "" {
		cfg.Parity = "N"
	}
	if cfg.StopBits == 0 {
		cfg.StopBits = 1
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = time.Second
	}
	trans := NewSerialTransport(cfg, SerialModeRTU)
	proto := NewRTUProtocol(trans, unitID)
	plc := &DeltaPLC{
		protocol: proto,
		config:   DeltaPLCConfig{UnitID: unitID},
		open:     trans.Open,
		close:    trans.Close,
		isOpen:   func() bool { return trans.port != nil },
	}
	return plc, nil
}

// NewDeltaPLCTCP returns a DeltaPLC using Modbus TCP.
func NewDeltaPLCTCP(host string, port int, unitID byte, timeout time.Duration) (*DeltaPLC, error) {
	if port <= 0 {
		port = 502
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	trans := NewTCPTransport(host, port, timeout)
	proto := NewTCPProtocol(trans, unitID)
	plc := &DeltaPLC{
		protocol: proto,
		config:   DeltaPLCConfig{UnitID: unitID},
		open:     trans.Open,
		close:    trans.Close,
		isOpen: func() bool {
			trans.mu.Lock()
			defer trans.mu.Unlock()
			return trans.conn != nil
		},
	}
	return plc, nil
}

// Open opens the connection (serial port or TCP). No-op if already open.
func (p *DeltaPLC) Open() error {
	return p.open()
}

// Close closes the connection.
func (p *DeltaPLC) Close() error {
	return p.close()
}

// IsOpen reports whether the connection is open.
func (p *DeltaPLC) IsOpen() bool {
	return p.isOpen()
}

// WordRead reads 16-bit registers starting at the given Delta address (e.g. "D100").
// Count is the number of words. Requests are split at MaxReadRegisters (18) and at
// the D4095/D4096 and M1535/M1536 Modbus gaps.
func (p *DeltaPLC) WordRead(address string, count int) ([]uint16, error) {
	if count <= 0 {
		return nil, fmt.Errorf("count must be positive: %w", ErrProtocol)
	}
	dev, err := parseDevice(address)
	if err != nil {
		return nil, err
	}
	var out []uint16
	for count > 0 {
		n, addr, err := nextSpan(&dev, count, MaxReadRegisters)
		if err != nil {
			return nil, err
		}
		regs, err := p.protocol.ReadHoldingRegisters(addr, uint16(n))
		if err != nil {
			return nil, err
		}
		if len(regs) != n {
			return nil, fmt.Errorf("register count: %w", ErrProtocol)
		}
		out = append(out, regs...)
		dev.index += n
		count -= n
	}
	return out, nil
}

// WordWrite writes 16-bit registers starting at the given Delta address.
// Requests are split at MaxWriteRegisters (16) and at the Modbus address gaps.
// A one-register chunk uses function 0x06.
func (p *DeltaPLC) WordWrite(address string, values []uint16) error {
	if len(values) == 0 {
		return nil
	}
	dev, err := parseDevice(address)
	if err != nil {
		return err
	}
	for len(values) > 0 {
		n, addr, err := nextSpan(&dev, len(values), MaxWriteRegisters)
		if err != nil {
			return err
		}
		if n == 1 {
			if err := p.protocol.WriteSingleRegister(addr, values[0]); err != nil {
				return err
			}
		} else if err := p.protocol.WriteMultipleRegisters(addr, values[:n]); err != nil {
			return err
		}
		dev.index += n
		values = values[n:]
	}
	return nil
}

// DwordRead reads 32-bit values (two consecutive registers each, little-endian: low word first).
// A value that straddles D4095/D4096 is read as two word requests.
func (p *DeltaPLC) DwordRead(address string, count int) ([]uint32, error) {
	if count <= 0 {
		return nil, fmt.Errorf("count must be positive: %w", ErrProtocol)
	}
	regs, err := p.WordRead(address, count*2)
	if err != nil {
		return nil, err
	}
	if len(regs) != count*2 {
		return nil, fmt.Errorf("register count: %w", ErrProtocol)
	}
	out := make([]uint32, count)
	for i := 0; i < count; i++ {
		low := regs[i*2]
		high := regs[i*2+1]
		out[i] = uint32(high)<<16 | uint32(low)
	}
	return out, nil
}

// DwordWrite writes 32-bit values (little-endian: low word at lower address).
// A value that straddles D4095/D4096 is written as two word requests.
func (p *DeltaPLC) DwordWrite(address string, values []uint32) error {
	if len(values) == 0 {
		return nil
	}
	regs := make([]uint16, len(values)*2)
	for i, v := range values {
		regs[i*2] = uint16(v)
		regs[i*2+1] = uint16(v >> 16)
	}
	return p.WordWrite(address, regs)
}

// ReadCoils reads coils (bit devices: S, Y, M, T, C) at the given address.
// Requests are split at MaxCoilsPerReq (255) and at the M1535/M1536 gap.
func (p *DeltaPLC) ReadCoils(address string, count int) ([]bool, error) {
	return p.readBits(address, count, p.protocol.ReadCoils)
}

// ReadInputs reads discrete inputs (e.g. X) at the given address.
func (p *DeltaPLC) ReadInputs(address string, count int) ([]bool, error) {
	return p.readBits(address, count, p.protocol.ReadDiscreteInputs)
}

func (p *DeltaPLC) readBits(address string, count int, read func(address, quantity uint16) ([]bool, error)) ([]bool, error) {
	if count <= 0 {
		return nil, fmt.Errorf("count must be positive: %w", ErrProtocol)
	}
	dev, err := parseDevice(address)
	if err != nil {
		return nil, err
	}
	var out []bool
	for count > 0 {
		n, addr, err := nextSpan(&dev, count, MaxCoilsPerReq)
		if err != nil {
			return nil, err
		}
		bits, err := read(addr, uint16(n))
		if err != nil {
			return nil, err
		}
		if len(bits) != n {
			return nil, fmt.Errorf("coil count: %w", ErrProtocol)
		}
		out = append(out, bits...)
		dev.index += n
		count -= n
	}
	return out, nil
}

// nextSpan limits n by the per-request cap and by the contiguous Modbus run
// that starts at dev.
func nextSpan(dev *deviceRef, want, limit int) (int, uint16, error) {
	n := dev.linearRun(want)
	if n <= 0 {
		return 0, 0, fmt.Errorf("address out of range: %w", ErrInvalidAddress)
	}
	if n > limit {
		n = limit
	}
	addr, err := dev.modbus()
	if err != nil {
		return 0, 0, err
	}
	return n, addr, nil
}

// WriteCoil writes a single coil.
func (p *DeltaPLC) WriteCoil(address string, value bool) error {
	addr, err := ParseDeltaAddress(address)
	if err != nil {
		return err
	}
	return p.protocol.WriteSingleCoil(addr, value)
}

// WriteCoils writes multiple coils. Splits into chunks of MaxCoilsPerReq (255)
// and at the M1535/M1536 gap.
func (p *DeltaPLC) WriteCoils(address string, values []bool) error {
	if len(values) == 0 {
		return nil
	}
	dev, err := parseDevice(address)
	if err != nil {
		return err
	}
	for len(values) > 0 {
		n, addr, err := nextSpan(&dev, len(values), MaxCoilsPerReq)
		if err != nil {
			return err
		}
		if err := p.protocol.WriteMultipleCoils(addr, values[:n]); err != nil {
			return err
		}
		dev.index += n
		values = values[n:]
	}
	return nil
}

// ReportSlaveID returns the slave ID response (function 0x11).
func (p *DeltaPLC) ReportSlaveID() (SlaveIDResponse, error) {
	data, err := p.protocol.ReportSlaveID()
	if err != nil {
		return SlaveIDResponse{}, err
	}
	if len(data) < 2 {
		return SlaveIDResponse{}, fmt.Errorf("short slave ID response: %w", ErrProtocol)
	}
	resp := SlaveIDResponse{
		SlaveID:   data[0],
		RunStatus: data[1],
	}
	if len(data) > 2 {
		resp.Data = make([]byte, len(data)-2)
		copy(resp.Data, data[2:])
	}
	return resp, nil
}
