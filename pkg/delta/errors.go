// Package delta provides a Modbus library for Delta DVP series PLCs.
package delta

import (
	"errors"
	"fmt"
)

// Sentinel errors for Modbus/Delta communication. Use errors.Is() to check.
var (
	ErrTimeout        = errors.New("modbus: timeout")
	ErrChecksum       = errors.New("modbus: checksum mismatch")
	ErrProtocol       = errors.New("modbus: protocol error")
	ErrIllegalCommand = errors.New("modbus: illegal command")
	ErrIllegalAddress = errors.New("modbus: illegal address")
	ErrIllegalValue   = errors.New("modbus: illegal value")
	ErrDeltaChecksum  = errors.New("modbus: delta checksum error")
	ErrInvalidAddress = errors.New("modbus: invalid delta address")
	ErrPortClosed     = errors.New("modbus: port is closed")
)

// ExceptionError is a Modbus exception response.
// Error text matches the historical "exception 0xNN: ..." strings, and Unwrap
// returns the sentinel for that code, so errors.Is keeps working.
type ExceptionError struct {
	Code byte
}

func (e *ExceptionError) Error() string {
	return fmt.Sprintf("exception 0x%02X: %s", e.Code, e.Unwrap().Error())
}

func (e *ExceptionError) Unwrap() error {
	switch e.Code {
	case 0x01:
		return ErrIllegalCommand
	case 0x02:
		return ErrIllegalAddress
	case 0x03:
		return ErrIllegalValue
	case 0x07:
		return ErrDeltaChecksum
	default:
		return ErrProtocol
	}
}

func exceptionError(code byte) error {
	return &ExceptionError{Code: code}
}
