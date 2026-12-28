package main

import (
	"encoding/binary"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func TestRefreshTaskXMLUsesUTF16LEWithBOM(t *testing.T) {
	xmlText := refreshTaskXML("S-1-5-21-1000", `C:\ProgramData\kube-token\scheduler\kube-token.exe`, time.Date(2026, 12, 28, 9, 30, 0, 0, time.FixedZone("CST", 8*3600)))
	if !strings.HasPrefix(xmlText, `<?xml version="1.0" encoding="UTF-16"?>`) {
		t.Fatalf("expected UTF-16 XML declaration, got: %q", xmlText[:min(48, len(xmlText))])
	}
	raw := encodeUTF16LEWithBOM(xmlText)
	if len(raw) < 2 || raw[0] != 0xFF || raw[1] != 0xFE {
		t.Fatalf("expected UTF-16LE BOM, got: %v", raw[:min(4, len(raw))])
	}
	if len(raw)%2 != 0 {
		t.Fatalf("expected even byte length for UTF-16LE, got %d", len(raw))
	}
	units := make([]uint16, (len(raw)-2)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(raw[2+i*2:])
	}
	decoded := string(utf16.Decode(units))
	if decoded != xmlText {
		t.Fatalf("round-trip mismatch:\ngot:  %q\nwant: %q", decoded, xmlText)
	}
}
