package delta

import (
	"encoding/hex"
	"fmt"
)

// ASCII protocol constants.
const (
	asciiStart = ':'
	asciiCR    = '\r'
	asciiLF    = '\n'
)

// Precomputed hex encoding table (uppercase): hexEncode[b] = two ASCII chars for byte b.
var hexEncodeTable [256][2]byte

func init() {
	for i := 0; i < 256; i++ {
		hexEncodeTable[i][0] = hexEncodeNibble(byte(i >> 4))
		hexEncodeTable[i][1] = hexEncodeNibble(byte(i & 0x0F))
	}
}

func hexEncodeNibble(b byte) byte {
	if b < 10 {
		return '0' + b
	}
	return 'A' + (b - 10)
}

// computeLRC returns the LRC (Longitudinal Redundancy Check) for Modbus ASCII.
// LRC = (~(sum of all payload bytes) + 1) & 0xFF
func computeLRC(payload []byte) byte {
	var sum byte
	for _, b := range payload {
		sum += b
	}
	return (^sum + 1) & 0xFF
}

// ASCIIProtocol implements Protocol for Modbus ASCII over a Transport.
type ASCIIProtocol struct {
	transport Transport
	unitID   byte
}

// NewASCIIProtocol returns an ASCII protocol using the given transport and unit ID (0-31).
func NewASCIIProtocol(transport Transport, unitID byte) *ASCIIProtocol {
	return &ASCIIProtocol{transport: transport, unitID: unitID}
}

// buildFrame encodes payload to ASCII frame: :<HEX><HEX_LRC>\r\n
func buildASCIIFrame(payload []byte) []byte {
	lrc := computeLRC(payload)
	// payload + LRC as bytes to hex-encode
	n := len(payload) + 1
	hexLen := n * 2
	out := make([]byte, 1+hexLen+2) // ':' + hex + "\r\n"
	out[0] = asciiStart
	for i, b := range payload {
		out[1+i*2] = hexEncodeTable[b][0]
		out[1+i*2+1] = hexEncodeTable[b][1]
	}
	out[1+len(payload)*2] = hexEncodeTable[lrc][0]
	out[1+len(payload)*2+1] = hexEncodeTable[lrc][1]
	out[1+hexLen] = asciiCR
	out[1+hexLen+1] = asciiLF
	return out
}

// parseASCIIFrame decodes an ASCII frame into binary. Returns payload (including LRC byte) or error.
func parseASCIIFrame(frame []byte) ([]byte, error) {
	if len(frame) < 3 || frame[0] != asciiStart {
		return nil, fmt.Errorf("invalid frame: %w", ErrProtocol)
	}
	end := len(frame)
	if end >= 2 && frame[end-2] == asciiCR && frame[end-1] == asciiLF {
		end -= 2
	}
	hexPart := frame[1:end]
	if len(hexPart)%2 != 0 {
		return nil, fmt.Errorf("odd hex length: %w", ErrProtocol)
	}
	decoded := make([]byte, len(hexPart)/2)
	_, err := hex.Decode(decoded, hexPart)
	if err != nil {
		return nil, fmt.Errorf("hex decode: %w", ErrProtocol)
	}
	if len(decoded) < 2 {
		return nil, fmt.Errorf("frame too short: %w", ErrProtocol)
	}
	payload := decoded[:len(decoded)-1]
	lrcGot := decoded[len(decoded)-1]
	lrcWant := computeLRC(payload)
	if lrcGot != lrcWant {
		return nil, fmt.Errorf("LRC mismatch: %w", ErrChecksum)
	}
	return decoded, nil
}

func (p *ASCIIProtocol) requestResponse(payload []byte) ([]byte, error) {
	// Clear stale/echo data before sending; do not clear after Write so we don't
	// wipe the PLC response at high baud (e.g. 921600) where it can arrive before we'd clear.
	if err := p.transport.ResetInputBuffer(); err != nil {
		return nil, err
	}
	frame := buildASCIIFrame(payload)
	if err := p.transport.Write(frame); err != nil {
		return nil, err
	}
	buf := make([]byte, 512)
	n, err := p.transport.ReadResponse(buf)
	if err != nil {
		return nil, err
	}
	decoded, err := parseASCIIFrame(buf[:n])
	if err != nil {
		return nil, err
	}
	// decoded = slaveAddr, funcCode, data...
	if len(decoded) < 2 {
		return nil, fmt.Errorf("short response: %w", ErrProtocol)
	}
	if decoded[0] != p.unitID {
		return nil, fmt.Errorf("slave ID mismatch: %w", ErrProtocol)
	}
	fc := decoded[1]
	if fc&0x80 != 0 {
		// exception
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
func (p *ASCIIProtocol) ReadCoils(address, quantity uint16) ([]bool, error) {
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
func (p *ASCIIProtocol) ReadDiscreteInputs(address, quantity uint16) ([]bool, error) {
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
func (p *ASCIIProtocol) ReadHoldingRegisters(address, quantity uint16) ([]uint16, error) {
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
func (p *ASCIIProtocol) WriteSingleCoil(address uint16, value bool) error {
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
func (p *ASCIIProtocol) WriteSingleRegister(address, value uint16) error {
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
func (p *ASCIIProtocol) WriteMultipleCoils(address uint16, values []bool) error {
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
func (p *ASCIIProtocol) WriteMultipleRegisters(address uint16, values []uint16) error {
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
func (p *ASCIIProtocol) ReportSlaveID() ([]byte, error) {
	payload := []byte{p.unitID, 0x11}
	return p.requestResponse(payload)
}

var _ Protocol = (*ASCIIProtocol)(nil)
