package delta

import (
	"bytes"
	"testing"
)

func TestStripEchoPrefix(t *testing.T) {
	sent := []byte{0x01, 0x06, 0x10, 0x00, 0x00, 0x01, 0x4C, 0xA1}
	resp := []byte{0x01, 0x03, 0x02, 0x00, 0x2A, 0x39, 0xC4}

	if got := stripEchoPrefix(sent, nil); got != nil {
		t.Fatalf("empty: %#v", got)
	}
	if got := stripEchoPrefix(sent, sent); got != nil {
		t.Fatalf("pure echo: %#v", got)
	}
	if got := stripEchoPrefix(sent, sent[:3]); got != nil {
		t.Fatalf("partial echo: %#v", got)
	}
	glued := append(append([]byte{}, sent...), resp...)
	if got := stripEchoPrefix(sent, glued); !bytes.Equal(got, resp) {
		t.Fatalf("echo plus response: % X", got)
	}
	if got := stripEchoPrefix(sent, resp); !bytes.Equal(got, resp) {
		t.Fatalf("response only: % X", got)
	}
}
