package delta

import (
	"fmt"
	"sync"
	"time"

	"go.bug.st/serial"
)

// Transport is the raw byte-level interface for sending and receiving Modbus data.
type Transport interface {
	Open() error
	Close() error
	Write(data []byte) error
	// ReadResponse reads a complete Modbus response into buf and returns the number of bytes read.
	// For ASCII: reads until \r\n terminator.
	// For RTU: uses inter-character timeout to detect frame end.
	// For TCP: reads MBAP header then exact PDU length.
	ReadResponse(buf []byte) (int, error)
	ResetInputBuffer() error
}

// SerialMode identifies ASCII vs RTU for serial ReadResponse behavior.
type SerialMode int

const (
	SerialModeASCII SerialMode = iota
	SerialModeRTU
)

// SerialTransport implements Transport over a serial port using go.bug.st/serial.
type SerialTransport struct {
	mu     sync.Mutex
	port   serial.Port
	config SerialConfig
	mode   SerialMode
}

// NewSerialTransport returns a serial transport for the given config and mode.
func NewSerialTransport(config SerialConfig, mode SerialMode) *SerialTransport {
	return &SerialTransport{config: config, mode: mode}
}

// Open opens the serial port and applies the configured baud, data bits, parity, and stop bits.
func (t *SerialTransport) Open() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.port != nil {
		return nil
	}
	mode := serialConfigToMode(t.config)
	port, err := serial.Open(t.config.Port, mode)
	if err != nil {
		return fmt.Errorf("open serial %s: %w", t.config.Port, err)
	}
	t.port = port
	timeout := t.config.Timeout
	if timeout <= 0 {
		timeout = time.Second
	}
	if err := port.SetReadTimeout(timeout); err != nil {
		_ = port.Close()
		t.port = nil
		return fmt.Errorf("set read timeout: %w", err)
	}
	return nil
}

// Close closes the serial port.
func (t *SerialTransport) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.port == nil {
		return nil
	}
	err := t.port.Close()
	t.port = nil
	if err != nil {
		return fmt.Errorf("close serial: %w", err)
	}
	return nil
}

// Write sends data and drains the output buffer. Does not call ResetInputBuffer so that
// RTU protocol can insert inter-frame delay before clearing the buffer.
func (t *SerialTransport) Write(data []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.port == nil {
		return fmt.Errorf("write: %w", ErrPortClosed)
	}
	_, err := t.port.Write(data)
	if err != nil {
		return fmt.Errorf("serial write: %w", err)
	}
	if err := t.port.Drain(); err != nil {
		return fmt.Errorf("serial drain: %w", err)
	}
	return nil
}

// ResetInputBuffer purges the serial read buffer (e.g. to discard TX echo on RS-485).
func (t *SerialTransport) ResetInputBuffer() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.port == nil {
		return fmt.Errorf("reset input buffer: %w", ErrPortClosed)
	}
	return t.port.ResetInputBuffer()
}

func (t *SerialTransport) responseTimeout() time.Duration {
	if t.config.Timeout > 0 {
		return t.config.Timeout
	}
	return time.Second
}

// readBurst reads until inter-character silence. firstTimeout applies only to the
// first byte. Zero bytes and no error means the wait expired with an empty buffer.
// The caller must not hold t.mu.
func (t *SerialTransport) readBurst(buf []byte, firstTimeout time.Duration) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.readBurstLocked(buf, firstTimeout)
}

func (t *SerialTransport) readBurstLocked(buf []byte, firstTimeout time.Duration) (int, error) {
	if t.port == nil {
		return 0, fmt.Errorf("read: %w", ErrPortClosed)
	}
	if len(buf) == 0 {
		return 0, nil
	}
	if firstTimeout <= 0 {
		firstTimeout = time.Millisecond
	}
	saved := t.responseTimeout()
	_ = t.port.SetReadTimeout(firstTimeout)
	defer func() { _ = t.port.SetReadTimeout(saved) }()
	got, err := t.port.Read(buf[:1])
	if err != nil {
		return 0, fmt.Errorf("serial read: %w", err)
	}
	if got == 0 {
		return 0, nil
	}
	n := 1
	_ = t.port.SetReadTimeout(t.interCharTimeout())
	for n < len(buf) {
		got, err = t.port.Read(buf[n : n+1])
		if err != nil {
			return n, fmt.Errorf("serial read: %w", err)
		}
		if got == 0 {
			break
		}
		n++
	}
	return n, nil
}

// ReadResponse reads a complete Modbus response. For ASCII, reads until \r\n.
// For RTU, uses inter-character timeout to detect frame end.
func (t *SerialTransport) ReadResponse(buf []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.port == nil {
		return 0, fmt.Errorf("read: %w", ErrPortClosed)
	}
	if len(buf) == 0 {
		return 0, nil
	}
	if t.mode == SerialModeASCII {
		return t.readResponseASCII(buf)
	}
	return t.readResponseRTU(buf)
}

func (t *SerialTransport) readResponseASCII(buf []byte) (int, error) {
	timeout := t.config.Timeout
	if timeout <= 0 {
		timeout = time.Second
	}
	_ = t.port.SetReadTimeout(timeout)
	n := 0
	for n < len(buf) {
		chunk := buf[n:]
		if len(chunk) > 64 {
			chunk = chunk[:64]
		}
		got, err := t.port.Read(chunk)
		if err != nil {
			return n, fmt.Errorf("serial read: %w", err)
		}
		if got == 0 {
			if n == 0 {
				return 0, fmt.Errorf("no response: %w", ErrTimeout)
			}
			break
		}
		n += got
		// Look for \r\n (frame end); return only up to and including \r\n
		for i := 1; i < n; i++ {
			if buf[i-1] == '\r' && buf[i] == '\n' {
				return i + 1, nil
			}
		}
		if n >= 2 && buf[n-2] == '\r' && buf[n-1] == '\n' {
			return n, nil
		}
	}
	return n, nil
}

func (t *SerialTransport) readResponseRTU(buf []byte) (int, error) {
	n, err := t.readBurstLocked(buf, t.responseTimeout())
	if err != nil {
		return n, err
	}
	if n == 0 {
		return 0, fmt.Errorf("no response: %w", ErrTimeout)
	}
	return n, nil
}

// interCharTimeout returns the RTU inter-character timeout: max(1.5ms, min(3.5*charTime, 10ms)).
func (t *SerialTransport) interCharTimeout() time.Duration {
	baud := t.config.BaudRate
	if baud <= 0 {
		baud = 9600
	}
	parityBit := 0
	if t.config.Parity != "N" && t.config.Parity != "" {
		parityBit = 1
	}
	dataBits := t.config.DataBits
	if dataBits <= 0 {
		dataBits = 8
	}
	stopBits := t.config.StopBits
	if stopBits <= 0 {
		stopBits = 1
	}
	charTime := time.Duration(1+dataBits+parityBit+stopBits) * time.Second / time.Duration(baud)
	inter := 35 * charTime / 10 // 3.5 * charTime
	if inter < 1500*time.Microsecond {
		inter = 1500 * time.Microsecond
	}
	if inter > 10*time.Millisecond {
		inter = 10 * time.Millisecond
	}
	return inter
}

// InterFrameDelay returns a turnaround delay for a frame of frameLen bytes.
// Clamped to 5–50 ms. The RTU client does not sleep this long before reading;
// it only drops bytes that are already buffered and match the request.
func (t *SerialTransport) InterFrameDelay(frameLen int) time.Duration {
	baud := t.config.BaudRate
	if baud <= 0 {
		baud = 9600
	}
	parityBit := 0
	if t.config.Parity != "N" && t.config.Parity != "" {
		parityBit = 1
	}
	dataBits := t.config.DataBits
	if dataBits <= 0 {
		dataBits = 8
	}
	stopBits := t.config.StopBits
	if stopBits <= 0 {
		stopBits = 1
	}
	charTime := time.Duration(1+dataBits+parityBit+stopBits) * time.Second / time.Duration(baud)
	delay := 35*charTime/10 + time.Duration(frameLen)*charTime
	if delay < 5*time.Millisecond {
		delay = 5 * time.Millisecond
	}
	if delay > 50*time.Millisecond {
		delay = 50 * time.Millisecond
	}
	return delay
}

func serialConfigToMode(c SerialConfig) *serial.Mode {
	baud := c.BaudRate
	if baud <= 0 {
		baud = 9600
	}
	dataBits := c.DataBits
	if dataBits <= 0 {
		dataBits = 7
	}
	parity := serial.NoParity
	switch c.Parity {
	case "E":
		parity = serial.EvenParity
	case "O":
		parity = serial.OddParity
	}
	stopBits := serial.OneStopBit
	if c.StopBits == 2 {
		stopBits = serial.TwoStopBits
	}
	return &serial.Mode{
		BaudRate: baud,
		DataBits: dataBits,
		Parity:   parity,
		StopBits: stopBits,
	}
}
