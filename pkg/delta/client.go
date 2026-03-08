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
	open    func() error
	close   func() error
	isOpen  func() bool
}

// SlaveIDResponse holds the result of Report Slave ID (function 0x11).
type SlaveIDResponse struct {
	SlaveID    byte
	RunStatus  byte
	Data       []byte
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
		config:  DeltaPLCConfig{UnitID: unitID},
		open:    trans.Open,
		close:   trans.Close,
		isOpen:  func() bool { return trans.port != nil },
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
		config:  DeltaPLCConfig{UnitID: unitID},
		open:    trans.Open,
		close:   trans.Close,
		isOpen:  func() bool { return trans.port != nil },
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
		config:  DeltaPLCConfig{UnitID: unitID},
		open:    trans.Open,
		close:   trans.Close,
		isOpen:  func() bool { return trans.conn != nil },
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
// Count is the number of words. Automatically splits into chunks of MaxReadRegisters (18).
func (p *DeltaPLC) WordRead(address string, count int) ([]uint16, error) {
	if count <= 0 {
		return nil, fmt.Errorf("count must be positive: %w", ErrProtocol)
	}
	addr, err := ParseDeltaAddress(address)
	if err != nil {
		return nil, err
	}
	var out []uint16
	for count > 0 {
		chunk := count
		if chunk > MaxReadRegisters {
			chunk = MaxReadRegisters
		}
		regs, err := p.protocol.ReadHoldingRegisters(addr, uint16(chunk))
		if err != nil {
			return nil, err
		}
		out = append(out, regs...)
		addr += uint16(chunk)
		count -= chunk
	}
	return out, nil
}

// WordWrite writes 16-bit registers starting at the given Delta address.
// Automatically splits into chunks of MaxWriteRegisters (16).
func (p *DeltaPLC) WordWrite(address string, values []uint16) error {
	if len(values) == 0 {
		return nil
	}
	addr, err := ParseDeltaAddress(address)
	if err != nil {
		return err
	}
	for len(values) > 0 {
		chunk := len(values)
		if chunk > MaxWriteRegisters {
			chunk = MaxWriteRegisters
		}
		if chunk == 1 {
			if err := p.protocol.WriteSingleRegister(addr, values[0]); err != nil {
				return err
			}
		} else {
			if err := p.protocol.WriteMultipleRegisters(addr, values[:chunk]); err != nil {
				return err
			}
		}
		addr += uint16(chunk)
		values = values[chunk:]
	}
	return nil
}

// DwordRead reads 32-bit values (two consecutive registers each, little-endian: low word first).
// Automatically splits into chunks of MaxReadDwords (9).
func (p *DeltaPLC) DwordRead(address string, count int) ([]uint32, error) {
	if count <= 0 {
		return nil, fmt.Errorf("count must be positive: %w", ErrProtocol)
	}
	addr, err := ParseDeltaAddress(address)
	if err != nil {
		return nil, err
	}
	var out []uint32
	for count > 0 {
		chunk := count
		if chunk > MaxReadDwords {
			chunk = MaxReadDwords
		}
		regCount := chunk * 2
		regs, err := p.protocol.ReadHoldingRegisters(addr, uint16(regCount))
		if err != nil {
			return nil, err
		}
		for i := 0; i < chunk; i++ {
			low := regs[i*2]
			high := regs[i*2+1]
			out = append(out, uint32(high)<<16|uint32(low))
		}
		addr += uint16(regCount)
		count -= chunk
	}
	return out, nil
}

// DwordWrite writes 32-bit values (little-endian: low word at lower address).
// Automatically splits into chunks of MaxWriteDwords (8).
func (p *DeltaPLC) DwordWrite(address string, values []uint32) error {
	if len(values) == 0 {
		return nil
	}
	addr, err := ParseDeltaAddress(address)
	if err != nil {
		return err
	}
	for len(values) > 0 {
		chunk := len(values)
		if chunk > MaxWriteDwords {
			chunk = MaxWriteDwords
		}
		regs := make([]uint16, chunk*2)
		for i := 0; i < chunk; i++ {
			regs[i*2] = uint16(values[i])
			regs[i*2+1] = uint16(values[i] >> 16)
		}
		if err := p.protocol.WriteMultipleRegisters(addr, regs); err != nil {
			return err
		}
		addr += uint16(chunk * 2)
		values = values[chunk:]
	}
	return nil
}

// ReadCoils reads coils (bit devices: S, Y, M, T, C) at the given address.
// Automatically splits into chunks of MaxCoilsPerReq (255).
func (p *DeltaPLC) ReadCoils(address string, count int) ([]bool, error) {
	if count <= 0 {
		return nil, fmt.Errorf("count must be positive: %w", ErrProtocol)
	}
	addr, err := ParseDeltaAddress(address)
	if err != nil {
		return nil, err
	}
	var out []bool
	for count > 0 {
		chunk := count
		if chunk > MaxCoilsPerReq {
			chunk = MaxCoilsPerReq
		}
		bits, err := p.protocol.ReadCoils(addr, uint16(chunk))
		if err != nil {
			return nil, err
		}
		out = append(out, bits...)
		addr += uint16(chunk)
		count -= chunk
	}
	return out, nil
}

// ReadInputs reads discrete inputs (e.g. X) at the given address.
func (p *DeltaPLC) ReadInputs(address string, count int) ([]bool, error) {
	if count <= 0 {
		return nil, fmt.Errorf("count must be positive: %w", ErrProtocol)
	}
	addr, err := ParseDeltaAddress(address)
	if err != nil {
		return nil, err
	}
	var out []bool
	for count > 0 {
		chunk := count
		if chunk > MaxCoilsPerReq {
			chunk = MaxCoilsPerReq
		}
		bits, err := p.protocol.ReadDiscreteInputs(addr, uint16(chunk))
		if err != nil {
			return nil, err
		}
		out = append(out, bits...)
		addr += uint16(chunk)
		count -= chunk
	}
	return out, nil
}

// WriteCoil writes a single coil.
func (p *DeltaPLC) WriteCoil(address string, value bool) error {
	addr, err := ParseDeltaAddress(address)
	if err != nil {
		return err
	}
	return p.protocol.WriteSingleCoil(addr, value)
}

// WriteCoils writes multiple coils. Splits into chunks of MaxCoilsPerReq (255).
func (p *DeltaPLC) WriteCoils(address string, values []bool) error {
	if len(values) == 0 {
		return nil
	}
	addr, err := ParseDeltaAddress(address)
	if err != nil {
		return err
	}
	for len(values) > 0 {
		chunk := values
		if len(chunk) > MaxCoilsPerReq {
			chunk = values[:MaxCoilsPerReq]
			values = values[MaxCoilsPerReq:]
		} else {
			values = nil
		}
		if err := p.protocol.WriteMultipleCoils(addr, chunk); err != nil {
			return err
		}
		addr += uint16(len(chunk))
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
