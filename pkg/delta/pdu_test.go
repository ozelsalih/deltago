package delta

import (
	"errors"
	"testing"
)

func TestCoilsFromBytes_ShortDoesNotPanic(t *testing.T) {
	_, err := coilsFromBytes([]byte{0x00}, 8)
	if !errors.Is(err, ErrProtocol) {
		t.Fatalf("short coils: got %v", err)
	}
	_, err = registersFromBytes([]byte{0x04, 0x00, 0x01, 0x00, 0x02}, 1)
	if !errors.Is(err, ErrProtocol) {
		t.Fatalf("long registers: got %v", err)
	}
}

func TestASCIIShortResponseDoesNotPanic(t *testing.T) {
	tr := &scriptTransport{frames: [][]byte{
		buildASCIIFrame([]byte{0x01, 0x01, 0x00}),
	}}
	p := NewASCIIProtocol(tr, 1)
	_, err := p.ReadCoils(0x0800, 8)
	if !errors.Is(err, ErrProtocol) {
		t.Fatalf("got %v", err)
	}
}

func TestExceptionErrorTextAndSentinel(t *testing.T) {
	err := exceptionError(0x02)
	if err.Error() != "exception 0x02: modbus: illegal address" {
		t.Fatalf("text = %q", err.Error())
	}
	if !errors.Is(err, ErrIllegalAddress) {
		t.Fatal("errors.Is sentinel")
	}
	var ex *ExceptionError
	if !errors.As(err, &ex) || ex.Code != 0x02 {
		t.Fatalf("errors.As = %v", ex)
	}
}

type scriptTransport struct {
	frames [][]byte
	n      int
}

func (s *scriptTransport) Open() error             { return nil }
func (s *scriptTransport) Close() error            { return nil }
func (s *scriptTransport) Write([]byte) error      { return nil }
func (s *scriptTransport) ResetInputBuffer() error { return nil }
func (s *scriptTransport) ReadResponse(buf []byte) (int, error) {
	if s.n >= len(s.frames) {
		return 0, ErrTimeout
	}
	n := copy(buf, s.frames[s.n])
	s.n++
	return n, nil
}
