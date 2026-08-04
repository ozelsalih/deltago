package delta

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"
)

// A Modbus/TCP PDU carries no unit ID -- it lives in the MBAP header. Padding the
// PDU with a trailing byte makes Delta reject the request, so these tests assert the
// exact bytes on the wire rather than just the decoded result.

// startModbusTCPServer accepts one connection and answers each request with respond(reqPDU).
// Every request frame received (MBAP header + PDU) is published on the returned channel.
func startModbusTCPServer(t *testing.T, respond func(reqPDU []byte) []byte) (string, int, <-chan []byte) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	reqs := make(chan []byte, 8)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			head := make([]byte, 6)
			if _, err := io.ReadFull(conn, head); err != nil {
				return
			}
			body := make([]byte, int(binary.BigEndian.Uint16(head[4:]))) // unit ID + PDU
			if _, err := io.ReadFull(conn, body); err != nil {
				return
			}
			reqs <- append(append([]byte{}, head...), body...)

			respPDU := respond(body[1:])
			out := make([]byte, 7+len(respPDU))
			copy(out, head[:4])
			binary.BigEndian.PutUint16(out[4:], uint16(1+len(respPDU)))
			out[6] = body[0]
			copy(out[7:], respPDU)
			if _, err := conn.Write(out); err != nil {
				return
			}
		}
	}()

	return "127.0.0.1", ln.Addr().(*net.TCPAddr).Port, reqs
}

func newTestTCPProtocol(t *testing.T, host string, port int, unitID byte) *TCPProtocol {
	t.Helper()
	tr := NewTCPTransport(host, port, 2*time.Second)
	if err := tr.Open(); err != nil {
		t.Fatalf("transport open: %v", err)
	}
	t.Cleanup(func() { _ = tr.Close() })
	return NewTCPProtocol(tr, unitID)
}

func TestTCPReadHoldingRegistersPDU(t *testing.T) {
	// Machine ID lives in D30 -> Modbus 0x101E.
	host, port, reqs := startModbusTCPServer(t, func([]byte) []byte {
		return []byte{0x03, 0x02, 0x01, 0x3B} // byte count 2, value 315
	})
	p := newTestTCPProtocol(t, host, port, 1)

	regs, err := p.ReadHoldingRegisters(0x101E, 1)
	if err != nil {
		t.Fatalf("ReadHoldingRegisters: %v", err)
	}
	if len(regs) != 1 || regs[0] != 315 {
		t.Errorf("regs = %v, want [315]", regs)
	}

	frame := <-reqs
	if len(frame) != 12 {
		t.Fatalf("request frame = %d bytes, want 12 (MBAP 7 + PDU 5): % X", len(frame), frame)
	}
	if got := int(binary.BigEndian.Uint16(frame[4:])); got != 6 {
		t.Errorf("MBAP length = %d, want 6 (unit ID + 5-byte PDU)", got)
	}
	want := []byte{0x03, 0x10, 0x1E, 0x00, 0x01}
	if !bytes.Equal(frame[7:], want) {
		t.Errorf("PDU = % X, want % X", frame[7:], want)
	}
}

func TestTCPWriteMultipleRegistersPDU(t *testing.T) {
	// Machine-direction flag lives in D2020 -> Modbus 0x17E4.
	host, port, reqs := startModbusTCPServer(t, func(req []byte) []byte {
		return []byte{0x10, req[1], req[2], req[3], req[4]}
	})
	p := newTestTCPProtocol(t, host, port, 1)

	if err := p.WriteMultipleRegisters(0x17E4, []uint16{1, 0x0203}); err != nil {
		t.Fatalf("WriteMultipleRegisters: %v", err)
	}

	frame := <-reqs
	want := []byte{0x10, 0x17, 0xE4, 0x00, 0x02, 0x04, 0x00, 0x01, 0x02, 0x03}
	if len(frame) != 7+len(want) {
		t.Fatalf("request frame = %d bytes, want %d: % X", len(frame), 7+len(want), frame)
	}
	if !bytes.Equal(frame[7:], want) {
		t.Errorf("PDU = % X, want % X", frame[7:], want)
	}
}

func TestTCPWriteMultipleCoilsPDU(t *testing.T) {
	host, port, reqs := startModbusTCPServer(t, func(req []byte) []byte {
		return []byte{0x0F, req[1], req[2], req[3], req[4]}
	})
	p := newTestTCPProtocol(t, host, port, 1)

	// 9 coils -> 2 data bytes: PDU = fc + address(2) + quantity(2) + byteCount(1) + 2.
	coils := []bool{true, false, true, false, false, false, false, false, true}
	if err := p.WriteMultipleCoils(0x0800, coils); err != nil {
		t.Fatalf("WriteMultipleCoils: %v", err)
	}

	frame := <-reqs
	want := []byte{0x0F, 0x08, 0x00, 0x00, 0x09, 0x02, 0x05, 0x01}
	if len(frame) != 7+len(want) {
		t.Fatalf("request frame = %d bytes, want %d: % X", len(frame), 7+len(want), frame)
	}
	if !bytes.Equal(frame[7:], want) {
		t.Errorf("PDU = % X, want % X", frame[7:], want)
	}
}
