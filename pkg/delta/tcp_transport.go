package delta

import (
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

// TCPTransport implements Transport over a TCP connection (Modbus TCP).
type TCPTransport struct {
	mu      sync.Mutex
	conn    net.Conn
	host    string
	port    int
	timeout time.Duration
}

// NewTCPTransport returns a TCP transport that will connect to host:port with the given timeout.
func NewTCPTransport(host string, port int, timeout time.Duration) *TCPTransport {
	if port <= 0 {
		port = 502
	}
	return &TCPTransport{host: host, port: port, timeout: timeout}
}

// Open dials the TCP connection.
func (t *TCPTransport) Open() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.conn != nil {
		return nil
	}
	timeout := t.timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	addr := net.JoinHostPort(t.host, fmt.Sprintf("%d", t.port))
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return fmt.Errorf("tcp dial %s: %w", addr, err)
	}
	t.conn = conn
	return nil
}

// Close closes the TCP connection.
func (t *TCPTransport) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.conn == nil {
		return nil
	}
	err := t.conn.Close()
	t.conn = nil
	if err != nil {
		return fmt.Errorf("tcp close: %w", err)
	}
	return nil
}

// Write sends data over the connection.
func (t *TCPTransport) Write(data []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.conn == nil {
		return fmt.Errorf("write: %w", ErrPortClosed)
	}
	t.setDeadline()
	_, err := t.conn.Write(data)
	if err != nil {
		return fmt.Errorf("tcp write: %w", err)
	}
	return nil
}

// ResetInputBuffer is a no-op for TCP (no serial buffer to clear).
func (t *TCPTransport) ResetInputBuffer() error {
	return nil
}

// ReadResponse reads the MBAP header (7 bytes), then reads exactly the PDU length given in the header.
// It writes the PDU bytes into buf and returns the number of PDU bytes read.
func (t *TCPTransport) ReadResponse(buf []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.conn == nil {
		return 0, fmt.Errorf("read: %w", ErrPortClosed)
	}
	t.setDeadline()
	header := make([]byte, 7)
	if _, err := io.ReadFull(t.conn, header); err != nil {
		if err == io.EOF {
			return 0, fmt.Errorf("connection closed: %w", ErrTimeout)
		}
		return 0, fmt.Errorf("read MBAP header: %w", err)
	}
	// Length is big-endian bytes 4-5: unit ID + PDU
	pduLen := int(header[4])<<8 | int(header[5])
	if pduLen < 1 {
		return 0, fmt.Errorf("invalid MBAP length: %w", ErrProtocol)
	}
	pduLen-- // subtract unit ID (already in header)
	if pduLen > len(buf) {
		return 0, fmt.Errorf("response too large: %w", ErrProtocol)
	}
	t.setDeadline()
	if _, err := io.ReadFull(t.conn, buf[:pduLen]); err != nil {
		if err == io.EOF {
			return 0, fmt.Errorf("connection closed: %w", ErrTimeout)
		}
		return 0, fmt.Errorf("read PDU: %w", err)
	}
	return pduLen, nil
}

func (t *TCPTransport) setDeadline() {
	if t.conn == nil || t.timeout <= 0 {
		return
	}
	deadline := time.Now().Add(t.timeout)
	_ = t.conn.SetDeadline(deadline)
}
