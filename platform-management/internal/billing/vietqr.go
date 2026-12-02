package billing

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// A VietQR payload is an EMVCo merchant-presented QR string with the NAPAS
// transfer-to-account template in tag 38. Each field is a two-digit tag, a
// two-digit length and the value; the string ends with tag 63 (CRC16-CCITT-FALSE
// over everything before the checksum, four upper-case hex digits).
const (
	vietQRGUID       = "A000000727" // NAPAS application id inside tag 38
	vietQRService    = "QRIBFTTA"   // transfer to an account number
	vietQRCurrency   = "704"        // ISO 4217 numeric code of VND
	vietQRCountry    = "VN"
	vietQRMaxContent = 25 // tag 62 sub-tag 08 limit banks apply to the note
	vietQRMaxAmount  = 9999999999999
	vietQRMaxAccount = 19
)

// ErrVietQR is wrapped by every error VietQRPayload returns.
var ErrVietQR = errors.New("billing: vietqr")

// VietQRPayload returns the payload of a dynamic, single-use VietQR code that
// transfers amount (whole VND, VAT included) to account at the bank with the
// six-digit bin, with content as the transfer note. It refuses an amount that
// is not positive, a malformed bin or account, and a note that is empty, too
// long, or holds anything but ASCII letters, digits and spaces.
func VietQRPayload(bin, account string, amount int64, content string) (string, error) {
	switch {
	case len(bin) != 6 || !allDigits(bin):
		return "", fmt.Errorf("%w: the bank bin must be six digits", ErrVietQR)
	case account == "" || len(account) > vietQRMaxAccount || !allDigits(account):
		return "", fmt.Errorf("%w: the account number must be 1 to %d digits", ErrVietQR, vietQRMaxAccount)
	case amount <= 0 || amount > vietQRMaxAmount:
		return "", fmt.Errorf("%w: the amount must be a positive whole number", ErrVietQR)
	case content == "" || len(content) > vietQRMaxContent:
		return "", fmt.Errorf("%w: the note must be 1 to %d characters", ErrVietQR, vietQRMaxContent)
	case strings.IndexFunc(content, func(r rune) bool { return !isNoteRune(r) }) >= 0:
		return "", fmt.Errorf("%w: the note may hold only letters, digits and spaces", ErrVietQR)
	}
	beneficiary := tlv("00", bin) + tlv("01", account)
	merchant := tlv("00", vietQRGUID) + tlv("01", beneficiary) + tlv("02", vietQRService)
	body := tlv("00", "01") + // payload format version
		tlv("01", "12") + // dynamic: one use, amount fixed
		tlv("38", merchant) +
		tlv("53", vietQRCurrency) +
		tlv("54", strconv.FormatInt(amount, 10)) +
		tlv("58", vietQRCountry) +
		tlv("62", tlv("08", content)) +
		"6304"
	return body + fmt.Sprintf("%04X", crc16CCITTFalse(body)), nil
}

func tlv(tag, value string) string { return fmt.Sprintf("%s%02d%s", tag, len(value), value) }

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func isNoteRune(r rune) bool {
	return r == ' ' || (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')
}

func crc16CCITTFalse(s string) uint16 {
	crc := uint16(0xFFFF)
	for i := 0; i < len(s); i++ {
		crc ^= uint16(s[i]) << 8
		for range 8 {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}
