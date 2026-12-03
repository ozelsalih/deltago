package delta

import (
	"fmt"
	"strconv"
	"strings"
)

// deviceRef is a Delta device letter plus its decimal index.
// X and Y indices are stored in decimal; the octal parse happens in parseDevice.
type deviceRef struct {
	letter string
	index  int
}

// ParseDeltaAddress converts a Delta PLC address string (e.g. "D100", "X17", "M1536")
// to a Modbus address. X and Y device indices are interpreted as octal.
// Returns ErrInvalidAddress for invalid device letters, out-of-range indices, or malformed input.
func ParseDeltaAddress(addr string) (uint16, error) {
	dev, err := parseDevice(addr)
	if err != nil {
		return 0, err
	}
	return dev.modbus()
}

func parseDevice(addr string) (deviceRef, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return deviceRef{}, fmt.Errorf("empty address: %w", ErrInvalidAddress)
	}
	letter := strings.ToUpper(addr[:1])
	numStr := addr[1:]
	if numStr == "" {
		return deviceRef{}, fmt.Errorf("missing index in %q: %w", addr, ErrInvalidAddress)
	}
	// X and Y use octal indices (0-377 octal).
	base := 10
	if letter == "X" || letter == "Y" {
		base = 8
	}
	index, err := strconv.ParseUint(numStr, base, 32)
	if err != nil {
		return deviceRef{}, fmt.Errorf("invalid index in %q: %w", addr, ErrInvalidAddress)
	}
	dev := deviceRef{letter: letter, index: int(index)}
	if _, err := dev.modbus(); err != nil {
		return deviceRef{}, err
	}
	return dev, nil
}

func (d deviceRef) modbus() (uint16, error) {
	idx := d.index
	switch d.letter {
	case "S":
		if idx < 0 || idx > 1023 {
			return 0, fmt.Errorf("S index out of range: %w", ErrInvalidAddress)
		}
		return uint16(0x0000 + idx), nil
	case "X":
		if idx < 0 || idx > 0o377 {
			return 0, fmt.Errorf("X index out of range (0-377 octal): %w", ErrInvalidAddress)
		}
		return uint16(0x0400 + idx), nil
	case "Y":
		if idx < 0 || idx > 0o377 {
			return 0, fmt.Errorf("Y index out of range (0-377 octal): %w", ErrInvalidAddress)
		}
		return uint16(0x0500 + idx), nil
	case "T":
		if idx < 0 || idx > 255 {
			return 0, fmt.Errorf("T index out of range: %w", ErrInvalidAddress)
		}
		return uint16(0x0600 + idx), nil
	case "M":
		if idx < 0 || idx > 4095 {
			return 0, fmt.Errorf("M index out of range: %w", ErrInvalidAddress)
		}
		if idx < 1536 {
			return uint16(0x0800 + idx), nil
		}
		return uint16(0xB000 + (idx - 1536)), nil
	case "C":
		if idx < 0 || idx > 255 {
			return 0, fmt.Errorf("C index out of range: %w", ErrInvalidAddress)
		}
		return uint16(0x0E00 + idx), nil
	case "D":
		if idx < 0 || idx > 9999 {
			return 0, fmt.Errorf("D index out of range: %w", ErrInvalidAddress)
		}
		if idx < 4096 {
			return uint16(0x1000 + idx), nil
		}
		return uint16(0x9000 + (idx - 4096)), nil
	default:
		return 0, fmt.Errorf("unknown device %q: %w", d.letter, ErrInvalidAddress)
	}
}

// linearRun is how many points from d stay on contiguous Modbus addresses.
// D4095/D4096 and M1535/M1536 are not contiguous. A non-positive result means
// d is outside the device.
func (d deviceRef) linearRun(want int) int {
	if want <= 0 {
		return 0
	}
	var remain int
	switch d.letter {
	case "S":
		remain = 1024 - d.index
	case "X", "Y", "T", "C":
		remain = 256 - d.index
	case "M":
		if d.index < 1536 {
			remain = 1536 - d.index
		} else {
			remain = 4096 - d.index
		}
	case "D":
		if d.index < 4096 {
			remain = 4096 - d.index
		} else {
			remain = 10000 - d.index
		}
	default:
		return 0
	}
	if remain <= 0 {
		return 0
	}
	if want < remain {
		return want
	}
	return remain
}
