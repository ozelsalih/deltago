// Package delta provides a Modbus library for Delta DVP series PLCs.
package delta

import "errors"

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
