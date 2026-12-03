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
	writeSingle   []writeSingleCall
	writeMulti    []writeMultiCall
}

type readRegCall struct {
	addr uint16
	qty  uint16
}

type writeSingleCall struct {
	addr  uint16
	value uint16
}

type writeMultiCall struct {
	addr   uint16
	values []uint16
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
	m.writeSingle = append(m.writeSingle, writeSingleCall{address, value})
	return nil
}
func (m *mockProtocol) WriteMultipleCoils(address uint16, values []bool) error {
	return errors.New("not implemented")
}
func (m *mockProtocol) WriteMultipleRegisters(address uint16, values []uint16) error {
	cp := append([]uint16(nil), values...)
	m.writeMulti = append(m.writeMulti, writeMultiCall{address, cp})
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
	calls         []readRegCall
}

func (m *mockCoilProtocol) ReadCoils(address, quantity uint16) ([]bool, error) {
	m.readCoilCalls++
	m.calls = append(m.calls, readRegCall{address, quantity})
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

func TestWordRead_SplitsAtD4096(t *testing.T) {
	mock := &mockProtocol{}
	plc := &DeltaPLC{protocol: mock, open: func() error { return nil }, close: func() error { return nil }, isOpen: func() bool { return true }}
	regs, err := plc.WordRead("D4090", 20)
	if err != nil {
		t.Fatalf("WordRead: %v", err)
	}
	if len(regs) != 20 {
		t.Fatalf("len = %d, want 20", len(regs))
	}
	if len(mock.readRegCalls) != 2 {
		t.Fatalf("calls = %d, want 2", len(mock.readRegCalls))
	}
	if mock.readRegCalls[0].addr != 0x1FFA || mock.readRegCalls[0].qty != 6 {
		t.Errorf("first = %#v, want addr 0x1FFA qty 6", mock.readRegCalls[0])
	}
	if mock.readRegCalls[1].addr != 0x9000 || mock.readRegCalls[1].qty != 14 {
		t.Errorf("second = %#v, want addr 0x9000 qty 14", mock.readRegCalls[1])
	}
}

func TestReadCoils_SplitsAtM1536(t *testing.T) {
	mock := &mockCoilProtocol{}
	plc := &DeltaPLC{protocol: mock, open: func() error { return nil }, close: func() error { return nil }, isOpen: func() bool { return true }}
	_, err := plc.ReadCoils("M1530", 20)
	if err != nil {
		t.Fatalf("ReadCoils: %v", err)
	}
	if len(mock.calls) != 2 {
		t.Fatalf("calls = %d, want 2", len(mock.calls))
	}
	if mock.calls[0].addr != 0x0DFA || mock.calls[0].qty != 6 {
		t.Errorf("first = %#v, want addr 0x0DFA qty 6", mock.calls[0])
	}
	if mock.calls[1].addr != 0xB000 || mock.calls[1].qty != 14 {
		t.Errorf("second = %#v, want addr 0xB000 qty 14", mock.calls[1])
	}
}

func TestDword_SplitsAcrossD4095(t *testing.T) {
	mock := &mockProtocol{}
	plc := &DeltaPLC{protocol: mock, open: func() error { return nil }, close: func() error { return nil }, isOpen: func() bool { return true }}
	got, err := plc.DwordRead("D4095", 1)
	if err != nil {
		t.Fatalf("DwordRead: %v", err)
	}
	if len(mock.readRegCalls) != 2 || mock.readRegCalls[0].addr != 0x1FFF || mock.readRegCalls[1].addr != 0x9000 {
		t.Fatalf("reads = %#v, want 0x1FFF then 0x9000", mock.readRegCalls)
	}
	if len(got) != 1 || got[0] != 0x90001FFF {
		t.Fatalf("value = %#x, want 0x90001FFF", got)
	}

	if err := plc.DwordWrite("D4095", []uint32{0x12345678}); err != nil {
		t.Fatalf("DwordWrite: %v", err)
	}
	if len(mock.writeSingle) != 2 {
		t.Fatalf("writes = %#v, want two single-register writes", mock.writeSingle)
	}
	if mock.writeSingle[0].addr != 0x1FFF || mock.writeSingle[0].value != 0x5678 {
		t.Errorf("low = %#v", mock.writeSingle[0])
	}
	if mock.writeSingle[1].addr != 0x9000 || mock.writeSingle[1].value != 0x1234 {
		t.Errorf("high = %#v", mock.writeSingle[1])
	}
}

func TestDwordWrite_StaysOneMultipleRequest(t *testing.T) {
	mock := &mockProtocol{}
	plc := &DeltaPLC{protocol: mock, open: func() error { return nil }, close: func() error { return nil }, isOpen: func() bool { return true }}
	if err := plc.DwordWrite("D1000", []uint32{0x12345678}); err != nil {
		t.Fatal(err)
	}
	if len(mock.writeSingle) != 0 || len(mock.writeMulti) != 1 {
		t.Fatalf("single=%v multi=%v", mock.writeSingle, mock.writeMulti)
	}
	got := mock.writeMulti[0]
	if got.addr != 0x13E8 || len(got.values) != 2 || got.values[0] != 0x5678 || got.values[1] != 0x1234 {
		t.Fatalf("write = %#v", got)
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
