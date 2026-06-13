// Package decode converts raw emulator memory bytes into score values.
package decode

import "fmt"

// Score decodes raw bytes into a score. encoding is "bcd", "binary", or
// "digits" (one decimal digit per byte, full byte value 0–9); order is "little" or
// "big" (byte order in memory).
func Score(b []byte, encoding, order string) (uint32, error) {
	buf := make([]byte, len(b))
	copy(buf, b)
	switch order {
	case "little":
		for i, j := 0, len(buf)-1; i < j; i, j = i+1, j-1 {
			buf[i], buf[j] = buf[j], buf[i]
		}
	case "big":
		// memory order already matches decode order
	default:
		return 0, fmt.Errorf("unknown byte order %q", order)
	}
	switch encoding {
	case "binary":
		var v uint32
		for _, by := range buf {
			v = v<<8 | uint32(by)
		}
		return v, nil
	case "bcd":
		var v uint32
		for _, by := range buf {
			hi, lo := by>>4, by&0x0F
			if hi > 9 || lo > 9 {
				return 0, fmt.Errorf("invalid BCD byte 0x%02X", by)
			}
			v = v*100 + uint32(hi)*10 + uint32(lo)
		}
		return v, nil
	case "digits":
		if len(buf) > 9 {
			return 0, fmt.Errorf("digits encoding supports at most 9 bytes, got %d", len(buf))
		}
		var v uint32
		for _, by := range buf {
			if by > 9 {
				return 0, fmt.Errorf("invalid digit byte 0x%02X", by)
			}
			v = v*10 + uint32(by)
		}
		return v, nil
	default:
		return 0, fmt.Errorf("unknown encoding %q", encoding)
	}
}
