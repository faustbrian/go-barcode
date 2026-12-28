// Package s10 calculates the check digit of a UPU S10 postal item serial
// number. It does not allocate serials or validate service and country codes.
package s10

import "errors"

// ErrInvalidSerial reports a serial number other than eight ASCII digits.
var ErrInvalidSerial = errors.New("s10: expected eight ASCII digits")

// CalculateCheckDigit returns the ASCII check digit for an eight-digit serial
// number, including any leading zeroes. Pass only the serial, not the service
// indicator, check digit or country code. Invalid input returns 0 and
// ErrInvalidSerial. The result does not establish that an item was issued.
func CalculateCheckDigit(serial string) (byte, error) {
	weights := [...]int{8, 6, 4, 2, 3, 5, 9, 7}
	if len(serial) != len(weights) {
		return 0, ErrInvalidSerial
	}

	sum := 0
	for i, weight := range weights {
		digit := serial[i]
		if digit < '0' || digit > '9' {
			return 0, ErrInvalidSerial
		}
		sum += int(digit-'0') * weight
	}

	// UPU S10-12 §5.4 assigns decimal digits to both two-digit results.
	switch result := 11 - sum%11; result {
	case 10:
		return '0', nil
	case 11:
		return '5', nil
	default:
		return byte('0' + result), nil
	}
}
