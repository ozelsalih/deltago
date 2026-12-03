package delta

import "fmt"

// coilsFromBytes decodes a Read Coils / Discrete Inputs PDU body
// (byte count followed by bit-packed data). quantity must be positive.
// The byte count has to match quantity; a short or long count is ErrProtocol.
func coilsFromBytes(data []byte, quantity int) ([]bool, error) {
	if quantity <= 0 || len(data) < 1 {
		return nil, fmt.Errorf("short response: %w", ErrProtocol)
	}
	need := (quantity + 7) / 8
	byteCount := int(data[0])
	if byteCount != need || len(data) < 1+byteCount {
		return nil, fmt.Errorf("response length: %w", ErrProtocol)
	}
	bits := data[1 : 1+byteCount]
	out := make([]bool, 0, quantity)
	for _, b := range bits {
		for bit := 0; bit < 8 && len(out) < quantity; bit++ {
			out = append(out, (b>>uint(bit))&1 == 1)
		}
	}
	if len(out) != quantity {
		return nil, fmt.Errorf("response length: %w", ErrProtocol)
	}
	return out, nil
}

// registersFromBytes decodes a Read Holding Registers PDU body
// (byte count followed by big-endian words). The byte count must be quantity*2.
func registersFromBytes(data []byte, quantity int) ([]uint16, error) {
	if quantity <= 0 || len(data) < 1 {
		return nil, fmt.Errorf("short read registers response: %w", ErrProtocol)
	}
	byteCount := int(data[0])
	if byteCount != quantity*2 || byteCount%2 != 0 || len(data) < 1+byteCount {
		return nil, fmt.Errorf("read registers length: %w", ErrProtocol)
	}
	regs := make([]uint16, quantity)
	for i := range regs {
		regs[i] = uint16(data[1+i*2])<<8 | uint16(data[1+i*2+1])
	}
	return regs, nil
}
