package s10_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/faustbrian/go-barcode/v2/s10"
)

func TestSerialCheckDigit(t *testing.T) {
	// UPU S10-12, §5.4 gives the first pair. The next two exercise
	// the special results for remainders zero and one.
	for _, test := range []struct {
		serial string
		want   byte
	}{
		{"47312482", '9'},
		{"00000000", '5'},
		{"00000008", '0'},
		{"10000000", '3'},
		{"01000000", '5'},
		{"00100000", '7'},
		{"00010000", '9'},
		{"00001000", '8'},
		{"00000100", '6'},
		{"00000010", '2'},
		{"00000001", '4'},
		{"99999999", '5'},
	} {
		got, err := s10.CalculateCheckDigit(test.serial)
		if err != nil || got != test.want {
			t.Errorf("serial %s: got %q, %v; want %q", test.serial, got, err, test.want)
		}
	}
}

func TestRejectMalformedSerial(t *testing.T) {
	for _, raw := range []string{
		"", "1234567", "123456789", "+1234567", "1234567 ", "12.34567",
		"1e234567", "123X5678", "0000000\x00", "123456７", "123456٧",
	} {
		got, err := s10.CalculateCheckDigit(raw)
		if got != 0 || !errors.Is(err, s10.ErrInvalidSerial) {
			t.Errorf("invalid serial of length %d: got %q, %v", len(raw), got, err)
		}
	}
}

func FuzzSerialCheckDigit(f *testing.F) {
	for _, raw := range []string{"47312482", "00000000", "00000008", "99999999", "12345x78", ""} {
		f.Add(raw)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		got, err := s10.CalculateCheckDigit(raw)
		if len(raw) != 8 || strings.Trim(raw, "0123456789") != "" {
			if got != 0 || !errors.Is(err, s10.ErrInvalidSerial) {
				t.Fatalf("malformed serial: got %q, %v", got, err)
			}
			return
		}
		if err != nil || got < '0' || got > '9' {
			t.Fatalf("valid serial: got %q, %v", got, err)
		}
	})
}
