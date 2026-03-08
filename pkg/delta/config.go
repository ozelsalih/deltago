package delta

import "time"

// SerialConfig holds serial port settings for ASCII or RTU communication.
type SerialConfig struct {
	Port     string        // "COM3", "/dev/ttyUSB0"
	BaudRate int           // default 9600
	DataBits int           // 7 for ASCII, 8 for RTU
	Parity   string        // "N", "E", "O"
	StopBits int           // 1 or 2
	Timeout  time.Duration // read timeout, default 1s
}

// DeltaPLCConfig holds PLC-level configuration.
type DeltaPLCConfig struct {
	UnitID byte // 0-31 (0 = broadcast)
}
