package delta

import (
	"errors"
	"testing"
)

func TestParseDeltaAddress_D(t *testing.T) {
	tests := []struct {
		addr   string
		want   uint16
		errMsg string
	}{
		{"D0", 0x1000, ""},
		{"D100", 0x1064, ""},
		{"D4095", 0x1FFF, ""},
		{"D4096", 0x9000, ""},
		{"D9999", 0xA70F, ""},
	}
	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			got, err := ParseDeltaAddress(tt.addr)
			if tt.errMsg != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tt.errMsg)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseDeltaAddress(%q): %v", tt.addr, err)
			}
			if got != tt.want {
				t.Errorf("ParseDeltaAddress(%q) = 0x%04X, want 0x%04X", tt.addr, got, tt.want)
			}
		})
	}
}

func TestParseDeltaAddress_M(t *testing.T) {
	tests := []struct {
		addr string
		want uint16
	}{
		{"M0", 0x0800},
		{"M1535", 0x0DFF},
		{"M1536", 0xB000},
		{"M4095", 0xB9FF},
	}
	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			got, err := ParseDeltaAddress(tt.addr)
			if err != nil {
				t.Fatalf("ParseDeltaAddress(%q): %v", tt.addr, err)
			}
			if got != tt.want {
				t.Errorf("ParseDeltaAddress(%q) = 0x%04X, want 0x%04X", tt.addr, got, tt.want)
			}
		})
	}
}

func TestParseDeltaAddress_X_Y_Octal(t *testing.T) {
	tests := []struct {
		addr string
		want uint16
	}{
		{"X0", 0x0400},
		{"X7", 0x0407},
		{"X10", 0x0408},  // octal 10 = decimal 8
		{"X17", 0x040F},  // octal 17 = decimal 15
		{"X177", 0x047F}, // octal 177 = decimal 127
		{"Y0", 0x0500},
		{"Y17", 0x050F},
	}
	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			got, err := ParseDeltaAddress(tt.addr)
			if err != nil {
				t.Fatalf("ParseDeltaAddress(%q): %v", tt.addr, err)
			}
			if got != tt.want {
				t.Errorf("ParseDeltaAddress(%q) = 0x%04X, want 0x%04X", tt.addr, got, tt.want)
			}
		})
	}
}

func TestParseDeltaAddress_S_T_C(t *testing.T) {
	tests := []struct {
		addr string
		want uint16
	}{
		{"S0", 0x0000},
		{"S1023", 0x03FF},
		{"T0", 0x0600},
		{"T255", 0x06FF},
		{"C0", 0x0E00},
		{"C199", 0x0EC7},
		{"C200", 0x0EC8},
		{"C255", 0x0EFF},
	}
	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			got, err := ParseDeltaAddress(tt.addr)
			if err != nil {
				t.Fatalf("ParseDeltaAddress(%q): %v", tt.addr, err)
			}
			if got != tt.want {
				t.Errorf("ParseDeltaAddress(%q) = 0x%04X, want 0x%04X", tt.addr, got, tt.want)
			}
		})
	}
}

func TestParseDeltaAddress_Invalid(t *testing.T) {
	invalid := []string{"Z100", "D-1", "D10000", ""}
	for _, addr := range invalid {
		t.Run(addr, func(t *testing.T) {
			_, err := ParseDeltaAddress(addr)
			if err == nil {
				t.Fatalf("ParseDeltaAddress(%q): expected error, got nil", addr)
			}
			if !errors.Is(err, ErrInvalidAddress) {
				t.Errorf("expected ErrInvalidAddress, got %v", err)
			}
		})
	}
}
