package delta

import (
	"bytes"
	"errors"
	"testing"
)

func TestComputeLRC_DeltaExample(t *testing.T) {
	// Delta docs: Reading 1 word from address 0x0401 of slave 01
	// Payload bytes: 01 + 03 + 04 + 01 + 00 + 01 = 0x0A
	// LRC = (~0x0A + 1) & 0xFF = 0xF6
	payload := []byte{0x01, 0x03, 0x04, 0x01, 0x00, 0x01}
	got := computeLRC(payload)
	if got != 0xF6 {
		t.Errorf("computeLRC(...) = 0x%02X, want 0xF6", got)
	}
}

func TestCRC16_ModbusVectors(t *testing.T) {
	// Standard Modbus CRC test: "123456789" (0x31..0x39) -> 0x4B37 (low byte first: 0x37, 0x4B)
	data := []byte("123456789")
	got := crc16Modbus(data)
	want := uint16(0x4B37)
	if got != want {
		t.Errorf("crc16Modbus(123456789) = 0x%04X, want 0x4B37", got)
	}
	// Empty: CRC of empty is initial 0xFFFF
	got0 := crc16Modbus(nil)
	if got0 != 0xFFFF {
		t.Errorf("crc16Modbus(nil) = 0x%04X, want 0xFFFF", got0)
	}
}

func TestASCIIFrameBuildParseRoundTrip(t *testing.T) {
	payload := []byte{0x01, 0x03, 0x04, 0x01, 0x00, 0x01}
	frame := buildASCIIFrame(payload)
	if frame[0] != ':' {
		t.Errorf("frame should start with ':'; got %q", frame[0])
	}
	if len(frame) < 3 || frame[len(frame)-2] != '\r' || frame[len(frame)-1] != '\n' {
		t.Errorf("frame should end with \\r\\n")
	}
	decoded, err := parseASCIIFrame(frame)
	if err != nil {
		t.Fatalf("parseASCIIFrame: %v", err)
	}
	// decoded includes LRC as last byte
	if len(decoded) != len(payload)+1 {
		t.Errorf("decoded length = %d, want %d", len(decoded), len(payload)+1)
	}
	if !bytes.Equal(decoded[:len(payload)], payload) {
		t.Errorf("decoded payload = %v, want %v", decoded[:len(payload)], payload)
	}
	if decoded[len(payload)] != computeLRC(payload) {
		t.Errorf("decoded LRC = 0x%02X, want 0x%02X", decoded[len(payload)], computeLRC(payload))
	}
}

func TestParseASCIIFrame_Invalid(t *testing.T) {
	// No leading colon
	_, err := parseASCIIFrame([]byte("0103030001F6\r\n"))
	if err == nil {
		t.Error("expected error for missing colon")
	}
	// Odd hex length
	_, err = parseASCIIFrame([]byte(":0103030001F\r\n"))
	if err == nil {
		t.Error("expected error for odd hex length")
	}
	// Bad hex
	_, err = parseASCIIFrame([]byte(":ZZ\r\n"))
	if err == nil {
		t.Error("expected error for bad hex")
	}
}

func TestRTUFrameBuildParseRoundTrip(t *testing.T) {
	payload := []byte{0x01, 0x03, 0x00, 0x00, 0x00, 0x01}
	frame := buildRTUFrame(payload)
	if len(frame) != len(payload)+2 {
		t.Errorf("RTU frame len = %d, want %d", len(frame), len(payload)+2)
	}
	crc := crc16Modbus(frame[:len(payload)])
	if frame[len(payload)] != byte(crc) || frame[len(payload)+1] != byte(crc>>8) {
		t.Errorf("RTU CRC in frame wrong")
	}
	decoded, err := parseRTUFrame(frame)
	if err != nil {
		t.Fatalf("parseRTUFrame: %v", err)
	}
	if !bytes.Equal(decoded, payload) {
		t.Errorf("decoded = %v, want %v", decoded, payload)
	}
}

func TestParseRTUFrame_BadCRC(t *testing.T) {
	payload := []byte{0x01, 0x03, 0x00, 0x00, 0x00, 0x01}
	frame := buildRTUFrame(payload)
	frame[len(frame)-1] ^= 0xFF
	_, err := parseRTUFrame(frame)
	if err == nil {
		t.Error("expected error for bad CRC")
	}
	if !errors.Is(err, ErrChecksum) {
		t.Errorf("expected ErrChecksum, got %v", err)
	}
}

func TestMBAPHeader(t *testing.T) {
	transID := uint16(1)
	unitID := byte(2)
	pduLen := 6
	header := buildMBAPHeader(transID, unitID, pduLen)
	if len(header) != 7 {
		t.Fatalf("MBAP header length = %d, want 7", len(header))
	}
	if header[0] != 0 || header[1] != 1 {
		t.Errorf("transaction ID: got %02X %02X", header[0], header[1])
	}
	if header[2] != 0 || header[3] != 0 {
		t.Errorf("protocol ID should be 0x0000")
	}
	length := int(header[4])<<8 | int(header[5])
	if length != 1+pduLen {
		t.Errorf("length = %d, want %d", length, 1+pduLen)
	}
	if header[6] != unitID {
		t.Errorf("unit ID = %d, want %d", header[6], unitID)
	}
	// Parse
	gotTransID, gotLen, gotUnitID := parseMBAPHeader(header)
	if gotTransID != transID || gotLen != 1+pduLen || gotUnitID != unitID {
		t.Errorf("parse MBAP: transID=%d len=%d unitID=%d", gotTransID, gotLen, gotUnitID)
	}
}

func TestExceptionResponseParsing(t *testing.T) {
	// Exception response: slave 1, func 0x83 (0x03|0x80), code 0x02 (illegal address)
	frame := buildASCIIFrame([]byte{0x01, 0x83, 0x02})
	decoded, err := parseASCIIFrame(frame)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(decoded) < 3 {
		t.Fatal("short decoded")
	}
	if decoded[0] != 0x01 || decoded[1] != 0x83 || decoded[2] != 0x02 {
		t.Errorf("decoded = %v", decoded)
	}
}
