package delta

import (
	"errors"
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
		return fmt.Errorf("tcp dial %s: %w", addr, wrapTimeout(err))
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
		return fmt.Errorf("tcp write: %w", wrapTimeout(err))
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
	_, _, n, err := t.readPDU(buf)
	return n, err
}

// readPDU reads one MBAP response. A timeout before any byte leaves the socket open.
// A short read after the header has started, or a PDU that does not fit in buf, closes it.
// The caller must not hold t.mu.
func (t *TCPTransport) readPDU(buf []byte) (transID uint16, unitID byte, n int, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.conn == nil {
		return 0, 0, 0, fmt.Errorf("read: %w", ErrPortClosed)
	}
	t.setDeadline()
	header := make([]byte, 7)
	hn, err := io.ReadFull(t.conn, header)
	if err != nil {
		if hn > 0 {
			t.closeLocked()
		}
		return 0, 0, 0, fmt.Errorf("read MBAP header: %w", wrapIOErr(err))
	}
	var length int
	transID, length, unitID = parseMBAPHeader(header)
	if header[2] != 0 || header[3] != 0 || length < 1 {
		t.closeLocked()
		return 0, 0, 0, fmt.Errorf("invalid MBAP length: %w", ErrProtocol)
	}
	pduLen := length - 1
	if pduLen > len(buf) {
		t.closeLocked()
		return 0, 0, 0, fmt.Errorf("response too large: %w", ErrProtocol)
	}
	t.setDeadline()
	pn, err := io.ReadFull(t.conn, buf[:pduLen])
	if err != nil {
		t.closeLocked()
		return 0, 0, pn, fmt.Errorf("read PDU: %w", wrapIOErr(err))
	}
	return transID, unitID, pduLen, nil
}

func (t *TCPTransport) closeLocked() {
	if t.conn == nil {
		return
	}
	_ = t.conn.Close()
	t.conn = nil
}

// wrapIOErr maps a dropped connection to ErrTimeout, as before, and a deadline to ErrTimeout.
func wrapIOErr(err error) error {
	if err == io.EOF || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("connection closed: %w", ErrTimeout)
	}
	return wrapTimeout(err)
}

// wrapTimeout attaches ErrTimeout when err is a network deadline. Other errors pass through.
func wrapTimeout(err error) error {
	if err == nil {
		return nil
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return errors.Join(ErrTimeout, err)
	}
	return err
}

func (t *TCPTransport) setDeadline() {
	if t.conn == nil || t.timeout <= 0 {
		return
	}
	deadline := time.Now().Add(t.timeout)
	_ = t.conn.SetDeadline(deadline)
}
