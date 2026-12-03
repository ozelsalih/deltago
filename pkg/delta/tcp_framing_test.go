package delta

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

func TestTCPExceptionIsIllegalAddress(t *testing.T) {
	host, port, _ := startModbusTCPServer(t, func([]byte) []byte {
		return []byte{0x83, 0x02}
	})
	p := newTestTCPProtocol(t, host, port, 1)
	_, err := p.ReadHoldingRegisters(0x101E, 1)
	if !errors.Is(err, ErrIllegalAddress) {
		t.Fatalf("got %v", err)
	}
	var ex *ExceptionError
	if !errors.As(err, &ex) || ex.Code != 0x02 {
		t.Fatalf("exception = %#v", ex)
	}
}

func TestTCPTransactionMismatchKeepsConnection(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		for i := 0; i < 2; i++ {
			head := make([]byte, 6)
			if _, err := io.ReadFull(c, head); err != nil {
				return
			}
			body := make([]byte, int(binary.BigEndian.Uint16(head[4:])))
			if _, err := io.ReadFull(c, body); err != nil {
				return
			}
			pdu := []byte{0x03, 0x02, 0x00, 0x01}
			out := make([]byte, 7+len(pdu))
			if i == 0 {
				out[0], out[1] = 0xFF, 0xFF
			} else {
				copy(out[:2], head[:2])
			}
			binary.BigEndian.PutUint16(out[4:], uint16(1+len(pdu)))
			out[6] = body[0]
			copy(out[7:], pdu)
			if _, err := c.Write(out); err != nil {
				return
			}
		}
	}()

	tr := NewTCPTransport("127.0.0.1", ln.Addr().(*net.TCPAddr).Port, time.Second)
	if err := tr.Open(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tr.Close() })
	p := NewTCPProtocol(tr, 1)
	if _, err := p.ReadHoldingRegisters(0, 1); !errors.Is(err, ErrProtocol) {
		t.Fatalf("mismatch: %v", err)
	}
	if tr.conn == nil {
		t.Fatal("transaction mismatch closed the socket")
	}
	regs, err := p.ReadHoldingRegisters(0, 1)
	if err != nil {
		t.Fatalf("second read: %v", err)
	}
	if len(regs) != 1 || regs[0] != 1 {
		t.Fatalf("regs = %v", regs)
	}
}

func TestTCPPartialHeaderClosesConnection(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 12)
		_, _ = io.ReadFull(c, buf)
		_, _ = c.Write([]byte{0x00, 0x00, 0x00})
		time.Sleep(500 * time.Millisecond)
	}()

	tr := NewTCPTransport("127.0.0.1", ln.Addr().(*net.TCPAddr).Port, 80*time.Millisecond)
	if err := tr.Open(); err != nil {
		t.Fatal(err)
	}
	p := NewTCPProtocol(tr, 1)
	_, err = p.ReadHoldingRegisters(0, 1)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("partial header: %v", err)
	}
	if tr.conn != nil {
		t.Fatal("partial header left the socket open")
	}
	_, err = p.ReadHoldingRegisters(0, 1)
	if !errors.Is(err, ErrPortClosed) {
		t.Fatalf("after close: %v", err)
	}
}

func TestTCPSilentServerIsTimeout(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	done := make(chan struct{})
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 12)
		_, _ = io.ReadFull(c, buf)
		<-done
	}()
	t.Cleanup(func() { close(done) })

	tr := NewTCPTransport("127.0.0.1", ln.Addr().(*net.TCPAddr).Port, 80*time.Millisecond)
	if err := tr.Open(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tr.Close() })
	p := NewTCPProtocol(tr, 1)
	_, err = p.ReadHoldingRegisters(0, 1)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("got %v", err)
	}
	if tr.conn == nil {
		t.Fatal("timeout with no bytes closed the socket")
	}
}

type timeoutNetError struct{}

func (timeoutNetError) Error() string   { return "i/o timeout" }
func (timeoutNetError) Timeout() bool   { return true }
func (timeoutNetError) Temporary() bool { return true }

func TestWrapTimeout(t *testing.T) {
	err := wrapTimeout(timeoutNetError{})
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("got %v", err)
	}
}
