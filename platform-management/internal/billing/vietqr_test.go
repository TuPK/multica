package billing

import (
	"errors"
	"strings"
	"testing"
)

// The expected strings were computed by a second, separate implementation (a
// short Python script that builds the tags and the checksum on its own) with the
// fake account 1234500067 and the fake bank bin 970400.
func TestVietQRPayloadMatchesIndependentVectors(t *testing.T) {
	for _, c := range []struct {
		amount  int64
		content string
		want    string
	}{
		{110000, "DLG7K3M9PQ2", "00020101021238540010A00000072701240006970400011012345000670208QRIBFTTA530370454061100005802VN62150811DLG7K3M9PQ26304CE51"},
		{1, "ABC123", "00020101021238540010A00000072701240006970400011012345000670208QRIBFTTA5303704540115802VN62100806ABC12363042BD3"},
		{9999999999, "A1B2C3D4E5F", "00020101021238540010A00000072701240006970400011012345000670208QRIBFTTA5303704541099999999995802VN62150811A1B2C3D4E5F63042939"},
		{327800, "DLGABCDEFGH", "00020101021238540010A00000072701240006970400011012345000670208QRIBFTTA530370454063278005802VN62150811DLGABCDEFGH6304DCCC"},
	} {
		got, err := VietQRPayload("970400", "1234500067", c.amount, c.content)
		if err != nil {
			t.Fatalf("amount %d: %v", c.amount, err)
		}
		if got != c.want {
			t.Fatalf("amount %d:\n got %s\nwant %s", c.amount, got, c.want)
		}
	}
}

func TestCRC16CCITTFalseCheckValue(t *testing.T) {
	if got := crc16CCITTFalse("123456789"); got != 0x29B1 {
		t.Fatalf("crc = %04X, want 29B1", got)
	}
}

func TestVietQRPayloadRefusesBadInput(t *testing.T) {
	long := strings.Repeat("A", 26)
	for name, c := range map[string]struct {
		bin, account string
		amount       int64
		content      string
	}{
		"zero amount":     {"970400", "1234500067", 0, "ABC"},
		"negative amount": {"970400", "1234500067", -5, "ABC"},
		"too long":        {"970400", "1234500067", 1000, long},
		"empty note":      {"970400", "1234500067", 1000, ""},
		"special char":    {"970400", "1234500067", 1000, "AB-C"},
		"accent":          {"970400", "1234500067", 1000, "ABé"},
		"bad bin":         {"9704", "1234500067", 1000, "ABC"},
		"bad account":     {"970400", "12 345", 1000, "ABC"},
		"empty account":   {"970400", "", 1000, "ABC"},
	} {
		got, err := VietQRPayload(c.bin, c.account, c.amount, c.content)
		if err == nil || got != "" || !errors.Is(err, ErrVietQR) {
			t.Errorf("%s: got %q, %v; want an ErrVietQR error", name, got, err)
		}
	}
}
