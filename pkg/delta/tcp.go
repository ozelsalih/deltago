package delta

import (
	"fmt"
	"sync"
)

// MBAP header: TransID(2) + ProtocolID(2) + Length(2) + UnitID(1) = 7 bytes
func buildMBAPHeader(transID uint16, unitID byte, pduLen int) []byte {
	header := make([]byte, 7)
	header[0] = byte(transID >> 8)
	header[1] = byte(transID)
	header[2] = 0
	header[3] = 0
	length := 1 + pduLen
	header[4] = byte(length >> 8)
	header[5] = byte(length)
	header[6] = unitID
	return header
}

func parseMBAPHeader(header []byte) (transID uint16, length int, unitID byte) {
	if len(header) < 7 {
		return 0, 0, 0
	}
	transID = uint16(header[0])<<8 | uint16(header[1])
	length = int(header[4])<<8 | int(header[5])
	unitID = header[6]
	return transID, length, unitID
}

// TCPProtocol implements Protocol for Modbus TCP.
type TCPProtocol struct {
	transport *TCPTransport
	unitID    byte
	transID   uint16
	mu        sync.Mutex
}

// NewTCPProtocol returns a TCP protocol using the given transport and unit ID (0-31).
func NewTCPProtocol(transport *TCPTransport, unitID byte) *TCPProtocol {
	return &TCPProtocol{transport: transport, unitID: unitID}
}

func (p *TCPProtocol) requestResponse(pdu []byte) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	transID := p.transID
	p.transID++
	header := buildMBAPHeader(transID, p.unitID, len(pdu))
	packet := make([]byte, len(header)+len(pdu))
	copy(packet, header)
	copy(packet[len(header):], pdu)
	if err := p.transport.Write(packet); err != nil {
		return nil, err
	}
	buf := make([]byte, 256)
	gotID, gotUnit, n, err := p.transport.readPDU(buf)
	if err != nil {
		return nil, err
	}
	if gotID != transID || gotUnit != p.unitID {
		return nil, fmt.Errorf("MBAP mismatch: %w", ErrProtocol)
	}
	if n < 2 {
		return nil, fmt.Errorf("short TCP response: %w", ErrProtocol)
	}
	// buf is the PDU: function code, then data. An exception is two bytes.
	if buf[0]&0x80 != 0 {
		return nil, exceptionError(buf[1])
	}
	return buf[1:n], nil
}

func (p *TCPProtocol) readCoilsOrInputs(fc byte, address, quantity uint16) ([]bool, error) {
	if quantity == 0 || quantity > 255 {
		return nil, fmt.Errorf("quantity out of range: %w", ErrProtocol)
	}
	pdu := []byte{
		fc,
		byte(address >> 8), byte(address),
		byte(quantity >> 8), byte(quantity),
	}
	data, err := p.requestResponse(pdu)
	if err != nil {
		return nil, err
	}
	return coilsFromBytes(data, int(quantity))
}

// ReadCoils implements Protocol.
func (p *TCPProtocol) ReadCoils(address, quantity uint16) ([]bool, error) {
	return p.readCoilsOrInputs(0x01, address, quantity)
}

// ReadDiscreteInputs implements Protocol.
func (p *TCPProtocol) ReadDiscreteInputs(address, quantity uint16) ([]bool, error) {
	return p.readCoilsOrInputs(0x02, address, quantity)
}

// ReadHoldingRegisters implements Protocol.
func (p *TCPProtocol) ReadHoldingRegisters(address, quantity uint16) ([]uint16, error) {
	if quantity == 0 || quantity > 125 {
		return nil, fmt.Errorf("quantity out of range: %w", ErrProtocol)
	}
	// PDU carries no unit ID (it lives in the MBAP header): fc + address + quantity.
	pdu := make([]byte, 5)
	pdu[0] = 0x03
	pdu[1] = byte(address >> 8)
	pdu[2] = byte(address)
	pdu[3] = byte(quantity >> 8)
	pdu[4] = byte(quantity)
	data, err := p.requestResponse(pdu)
	if err != nil {
		return nil, err
	}
	return registersFromBytes(data, int(quantity))
}

// WriteSingleCoil implements Protocol.
func (p *TCPProtocol) WriteSingleCoil(address uint16, value bool) error {
	var v uint16 = 0x0000
	if value {
		v = 0xFF00
	}
	pdu := []byte{
		0x05,
		byte(address >> 8), byte(address),
		byte(v >> 8), byte(v),
	}
	_, err := p.requestResponse(pdu)
	return err
}

// WriteSingleRegister implements Protocol.
func (p *TCPProtocol) WriteSingleRegister(address, value uint16) error {
	pdu := []byte{
		0x06,
		byte(address >> 8), byte(address),
		byte(value >> 8), byte(value),
	}
	_, err := p.requestResponse(pdu)
	return err
}

// WriteMultipleCoils implements Protocol.
func (p *TCPProtocol) WriteMultipleCoils(address uint16, values []bool) error {
	if len(values) == 0 || len(values) > 255 {
		return fmt.Errorf("coil count out of range: %w", ErrProtocol)
	}
	byteCount := (len(values) + 7) / 8
	pdu := make([]byte, 6+byteCount)
	pdu[0] = 0x0F
	pdu[1] = byte(address >> 8)
	pdu[2] = byte(address)
	pdu[3] = byte(uint16(len(values)) >> 8)
	pdu[4] = byte(uint16(len(values)))
	pdu[5] = byte(byteCount)
	for i, v := range values {
		if v {
			pdu[6+i/8] |= 1 << uint(i%8)
		}
	}
	_, err := p.requestResponse(pdu)
	return err
}

// WriteMultipleRegisters implements Protocol.
func (p *TCPProtocol) WriteMultipleRegisters(address uint16, values []uint16) error {
	if len(values) == 0 || len(values) > 123 {
		return fmt.Errorf("register count out of range: %w", ErrProtocol)
	}
	pdu := make([]byte, 6+len(values)*2)
	pdu[0] = 0x10
	pdu[1] = byte(address >> 8)
	pdu[2] = byte(address)
	pdu[3] = byte(uint16(len(values)) >> 8)
	pdu[4] = byte(uint16(len(values)))
	pdu[5] = byte(len(values) * 2)
	for i, v := range values {
		pdu[6+i*2] = byte(v >> 8)
		pdu[6+i*2+1] = byte(v)
	}
	_, err := p.requestResponse(pdu)
	return err
}

// ReportSlaveID implements Protocol.
func (p *TCPProtocol) ReportSlaveID() ([]byte, error) {
	pdu := []byte{0x11}
	return p.requestResponse(pdu)
}

var _ Protocol = (*TCPProtocol)(nil)
