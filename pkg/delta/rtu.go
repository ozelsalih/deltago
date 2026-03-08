package delta

import (
	"fmt"
	"time"
)

// CRC16 Modbus: polynomial 0xA001, initial 0xFFFF, result little-endian (low byte first).
var crc16Table [256]uint16

func init() {
	const poly = 0xA001
	for i := 0; i < 256; i++ {
		crc := uint16(i)
		for j := 0; j < 8; j++ {
			if crc&1 != 0 {
				crc = (crc >> 1) ^ poly
			} else {
				crc >>= 1
			}
		}
		crc16Table[i] = crc
	}
}

func crc16Modbus(data []byte) uint16 {
	crc := uint16(0xFFFF)
	for _, b := range data {
		crc = (crc >> 8) ^ crc16Table[byte(crc)^b]
	}
	return crc
}

func buildRTUFrame(payload []byte) []byte {
	crc := crc16Modbus(payload)
	out := make([]byte, len(payload)+2)
	copy(out, payload)
	out[len(payload)] = byte(crc)
	out[len(payload)+1] = byte(crc >> 8)
	return out
}

func parseRTUFrame(frame []byte) ([]byte, error) {
	if len(frame) < 4 {
		return nil, fmt.Errorf("RTU frame too short: %w", ErrProtocol)
	}
	payload := frame[:len(frame)-2]
	gotCRC := uint16(frame[len(frame)-1])<<8 | uint16(frame[len(frame)-2])
	wantCRC := crc16Modbus(payload)
	if gotCRC != wantCRC {
		return nil, fmt.Errorf("CRC mismatch: %w", ErrChecksum)
	}
	return payload, nil
}

// RTUProtocol implements Protocol for Modbus RTU over a Transport.
type RTUProtocol struct {
	transport *SerialTransport
	unitID   byte
}

// NewRTUProtocol returns an RTU protocol using the given serial transport and unit ID (0-31).
func NewRTUProtocol(transport *SerialTransport, unitID byte) *RTUProtocol {
	return &RTUProtocol{transport: transport, unitID: unitID}
}

func (p *RTUProtocol) requestResponse(payload []byte) ([]byte, error) {
	frame := buildRTUFrame(payload)
	if err := p.transport.Write(frame); err != nil {
		return nil, err
	}
	time.Sleep(p.transport.InterFrameDelay(len(frame)))
	if err := p.transport.ResetInputBuffer(); err != nil {
		return nil, err
	}
	buf := make([]byte, 256)
	n, err := p.transport.ReadResponse(buf)
	if err != nil {
		return nil, err
	}
	decoded, err := parseRTUFrame(buf[:n])
	if err != nil {
		return nil, err
	}
	if len(decoded) < 2 {
		return nil, fmt.Errorf("short response: %w", ErrProtocol)
	}
	if decoded[0] != p.unitID {
		return nil, fmt.Errorf("slave ID mismatch: %w", ErrProtocol)
	}
	fc := decoded[1]
	if fc&0x80 != 0 {
		if len(decoded) < 3 {
			return nil, fmt.Errorf("exception response: %w", ErrProtocol)
		}
		code := decoded[2]
		switch code {
		case 0x01:
			return nil, fmt.Errorf("exception 0x01: %w", ErrIllegalCommand)
		case 0x02:
			return nil, fmt.Errorf("exception 0x02: %w", ErrIllegalAddress)
		case 0x03:
			return nil, fmt.Errorf("exception 0x03: %w", ErrIllegalValue)
		case 0x07:
			return nil, fmt.Errorf("exception 0x07: %w", ErrDeltaChecksum)
		default:
			return nil, fmt.Errorf("exception 0x%02X: %w", code, ErrProtocol)
		}
	}
	return decoded[2:], nil
}

// ReadCoils implements Protocol.
func (p *RTUProtocol) ReadCoils(address, quantity uint16) ([]bool, error) {
	if quantity == 0 || quantity > 255 {
		return nil, fmt.Errorf("quantity out of range: %w", ErrProtocol)
	}
	payload := []byte{
		p.unitID,
		0x01,
		byte(address >> 8), byte(address),
		byte(quantity >> 8), byte(quantity),
	}
	data, err := p.requestResponse(payload)
	if err != nil {
		return nil, err
	}
	if len(data) < 2 {
		return nil, fmt.Errorf("short read coils response: %w", ErrProtocol)
	}
	byteCount := int(data[0])
	if len(data) < 1+byteCount {
		return nil, fmt.Errorf("read coils length: %w", ErrProtocol)
	}
	bits := data[1 : 1+byteCount]
	out := make([]bool, 0, quantity)
	for _, b := range bits {
		for bit := 0; bit < 8 && len(out) < int(quantity); bit++ {
			out = append(out, (b>>uint(bit))&1 == 1)
		}
		if len(out) >= int(quantity) {
			break
		}
	}
	return out[:quantity], nil
}

// ReadDiscreteInputs implements Protocol.
func (p *RTUProtocol) ReadDiscreteInputs(address, quantity uint16) ([]bool, error) {
	if quantity == 0 || quantity > 255 {
		return nil, fmt.Errorf("quantity out of range: %w", ErrProtocol)
	}
	payload := []byte{
		p.unitID,
		0x02,
		byte(address >> 8), byte(address),
		byte(quantity >> 8), byte(quantity),
	}
	data, err := p.requestResponse(payload)
	if err != nil {
		return nil, err
	}
	if len(data) < 2 {
		return nil, fmt.Errorf("short read inputs response: %w", ErrProtocol)
	}
	byteCount := int(data[0])
	if len(data) < 1+byteCount {
		return nil, fmt.Errorf("read inputs length: %w", ErrProtocol)
	}
	bits := data[1 : 1+byteCount]
	out := make([]bool, 0, quantity)
	for _, b := range bits {
		for bit := 0; bit < 8 && len(out) < int(quantity); bit++ {
			out = append(out, (b>>uint(bit))&1 == 1)
		}
		if len(out) >= int(quantity) {
			break
		}
	}
	return out[:quantity], nil
}

// ReadHoldingRegisters implements Protocol.
func (p *RTUProtocol) ReadHoldingRegisters(address, quantity uint16) ([]uint16, error) {
	if quantity == 0 || quantity > 125 {
		return nil, fmt.Errorf("quantity out of range: %w", ErrProtocol)
	}
	payload := []byte{
		p.unitID,
		0x03,
		byte(address >> 8), byte(address),
		byte(quantity >> 8), byte(quantity),
	}
	data, err := p.requestResponse(payload)
	if err != nil {
		return nil, err
	}
	if len(data) < 2 {
		return nil, fmt.Errorf("short read registers response: %w", ErrProtocol)
	}
	byteCount := int(data[0])
	if len(data) < 1+byteCount || byteCount%2 != 0 {
		return nil, fmt.Errorf("read registers length: %w", ErrProtocol)
	}
	regs := make([]uint16, byteCount/2)
	for i := range regs {
		regs[i] = uint16(data[1+i*2])<<8 | uint16(data[1+i*2+1])
	}
	return regs, nil
}

// WriteSingleCoil implements Protocol.
func (p *RTUProtocol) WriteSingleCoil(address uint16, value bool) error {
	var v uint16 = 0x0000
	if value {
		v = 0xFF00
	}
	payload := []byte{
		p.unitID,
		0x05,
		byte(address >> 8), byte(address),
		byte(v >> 8), byte(v),
	}
	_, err := p.requestResponse(payload)
	return err
}

// WriteSingleRegister implements Protocol.
func (p *RTUProtocol) WriteSingleRegister(address, value uint16) error {
	payload := []byte{
		p.unitID,
		0x06,
		byte(address >> 8), byte(address),
		byte(value >> 8), byte(value),
	}
	_, err := p.requestResponse(payload)
	return err
}

// WriteMultipleCoils implements Protocol.
func (p *RTUProtocol) WriteMultipleCoils(address uint16, values []bool) error {
	if len(values) == 0 || len(values) > 255 {
		return fmt.Errorf("coil count out of range: %w", ErrProtocol)
	}
	byteCount := (len(values) + 7) / 8
	payload := make([]byte, 6+1+byteCount)
	payload[0] = p.unitID
	payload[1] = 0x0F
	payload[2] = byte(address >> 8)
	payload[3] = byte(address)
	payload[4] = byte(uint16(len(values)) >> 8)
	payload[5] = byte(uint16(len(values)))
	payload[6] = byte(byteCount)
	for i, v := range values {
		if v {
			payload[7+i/8] |= 1 << uint(i%8)
		}
	}
	_, err := p.requestResponse(payload)
	return err
}

// WriteMultipleRegisters implements Protocol.
func (p *RTUProtocol) WriteMultipleRegisters(address uint16, values []uint16) error {
	if len(values) == 0 || len(values) > 123 {
		return fmt.Errorf("register count out of range: %w", ErrProtocol)
	}
	payload := make([]byte, 6+1+len(values)*2)
	payload[0] = p.unitID
	payload[1] = 0x10
	payload[2] = byte(address >> 8)
	payload[3] = byte(address)
	payload[4] = byte(uint16(len(values)) >> 8)
	payload[5] = byte(uint16(len(values)))
	payload[6] = byte(len(values) * 2)
	for i, v := range values {
		payload[7+i*2] = byte(v >> 8)
		payload[7+i*2+1] = byte(v)
	}
	_, err := p.requestResponse(payload)
	return err
}

// ReportSlaveID implements Protocol.
func (p *RTUProtocol) ReportSlaveID() ([]byte, error) {
	payload := []byte{p.unitID, 0x11}
	return p.requestResponse(payload)
}

// Ensure RTUProtocol implements Protocol at compile time.
var _ Protocol = (*RTUProtocol)(nil)
