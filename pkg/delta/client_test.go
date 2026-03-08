package delta

import (
	"errors"
	"testing"
)

// mockProtocol records calls and returns configurable results for testing chunking.
type mockProtocol struct {
	readRegCalls  []readRegCall
	readRegResult [][]uint16
	readRegErr    error
}

type readRegCall struct {
	addr uint16
	qty  uint16
}

func (m *mockProtocol) ReadCoils(address, quantity uint16) ([]bool, error) {
	return nil, errors.New("not implemented")
}
func (m *mockProtocol) ReadDiscreteInputs(address, quantity uint16) ([]bool, error) {
	return nil, errors.New("not implemented")
}
func (m *mockProtocol) ReadHoldingRegisters(address, quantity uint16) ([]uint16, error) {
	if m.readRegErr != nil {
		return nil, m.readRegErr
	}
	// Return dummy data of requested length
	out := make([]uint16, quantity)
	for i := range out {
		out[i] = uint16(int(address) + i)
	}
	m.readRegCalls = append(m.readRegCalls, readRegCall{address, quantity})
	return out, nil
}
func (m *mockProtocol) WriteSingleCoil(address uint16, value bool) error {
	return errors.New("not implemented")
}
func (m *mockProtocol) WriteSingleRegister(address, value uint16) error {
	return errors.New("not implemented")
}
func (m *mockProtocol) WriteMultipleCoils(address uint16, values []bool) error {
	return errors.New("not implemented")
}
func (m *mockProtocol) WriteMultipleRegisters(address uint16, values []uint16) error {
	return nil
}
func (m *mockProtocol) ReportSlaveID() ([]byte, error) {
	return nil, errors.New("not implemented")
}

func TestWordRead_Chunking(t *testing.T) {
	mock := &mockProtocol{}
	plc := &DeltaPLC{
		protocol: mock,
		config:   DeltaPLCConfig{},
		open:     func() error { return nil },
		close:    func() error { return nil },
		isOpen:   func() bool { return true },
	}
	// Override protocol for test: we need to inject a protocol that records chunk sizes.
	// WordRead uses ParseDeltaAddress("D0") -> 0x1000, then chunks of 18.
	regs, err := plc.WordRead("D0", 20)
	if err != nil {
		t.Fatalf("WordRead: %v", err)
	}
	if len(regs) != 20 {
		t.Errorf("len(regs) = %d, want 20", len(regs))
	}
	if len(mock.readRegCalls) != 2 {
		t.Fatalf("expected 2 ReadHoldingRegisters calls, got %d", len(mock.readRegCalls))
	}
	if mock.readRegCalls[0].qty != 18 || mock.readRegCalls[1].qty != 2 {
		t.Errorf("chunks: want [18, 2], got [%d, %d]", mock.readRegCalls[0].qty, mock.readRegCalls[1].qty)
	}
}

func TestReadCoils_Chunking(t *testing.T) {
	// 255 -> one chunk, 256 -> two chunks [255, 1]
	mock := &mockCoilProtocol{}
	plc := &DeltaPLC{
		protocol: mock,
		open:     func() error { return nil },
		close:    func() error { return nil },
		isOpen:   func() bool { return true },
	}
	_, err := plc.ReadCoils("M0", 255)
	if err != nil {
		t.Fatalf("ReadCoils 255: %v", err)
	}
	if mock.readCoilCalls != 1 {
		t.Errorf("255 coils: expected 1 call, got %d", mock.readCoilCalls)
	}
	mock.readCoilCalls = 0
	_, err = plc.ReadCoils("M0", 256)
	if err != nil {
		t.Fatalf("ReadCoils 256: %v", err)
	}
	if mock.readCoilCalls != 2 {
		t.Errorf("256 coils: expected 2 calls, got %d", mock.readCoilCalls)
	}
}

type mockCoilProtocol struct {
	readCoilCalls int
}

func (m *mockCoilProtocol) ReadCoils(address, quantity uint16) ([]bool, error) {
	m.readCoilCalls++
	out := make([]bool, quantity)
	return out, nil
}
func (m *mockCoilProtocol) ReadDiscreteInputs(address, quantity uint16) ([]bool, error) {
	return nil, errors.New("not implemented")
}
func (m *mockCoilProtocol) ReadHoldingRegisters(address, quantity uint16) ([]uint16, error) {
	return nil, errors.New("not implemented")
}
func (m *mockCoilProtocol) WriteSingleCoil(address uint16, value bool) error {
	return nil
}
func (m *mockCoilProtocol) WriteSingleRegister(address, value uint16) error {
	return errors.New("not implemented")
}
func (m *mockCoilProtocol) WriteMultipleCoils(address uint16, values []bool) error {
	return nil
}
func (m *mockCoilProtocol) WriteMultipleRegisters(address uint16, values []uint16) error {
	return errors.New("not implemented")
}
func (m *mockCoilProtocol) ReportSlaveID() ([]byte, error) {
	return nil, errors.New("not implemented")
}

func TestDwordAssembly(t *testing.T) {
	// DWord little-endian: [low, high] -> low | (high<<16)
	// [0x1234, 0x5678] -> 0x56781234
	low, high := uint16(0x1234), uint16(0x5678)
	dword := uint32(high)<<16 | uint32(low)
	if dword != 0x56781234 {
		t.Errorf("Dword assembly: got 0x%08X, want 0x56781234", dword)
	}
	// Reverse for write
	if uint16(dword) != 0x1234 || uint16(dword>>16) != 0x5678 {
		t.Errorf("Dword split: low=0x%04X high=0x%04X", uint16(dword), uint16(dword>>16))
	}
}

func TestWordRead_InvalidAddress(t *testing.T) {
	mock := &mockProtocol{}
	plc := &DeltaPLC{protocol: mock, open: func() error { return nil }, close: func() error { return nil }, isOpen: func() bool { return true }}
	_, err := plc.WordRead("Z100", 1)
	if err == nil {
		t.Fatal("expected error for Z100")
	}
	if !errors.Is(err, ErrInvalidAddress) {
		t.Errorf("expected ErrInvalidAddress, got %v", err)
	}
}
