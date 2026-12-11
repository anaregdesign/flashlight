package hitchstore

import (
	"bytes"
	"encoding/binary"
	"math"
	"math/big"
	"unicode/utf8"

	"github.com/anaregdesign/flashlight/server/internal/document"
)

const (
	// Each decimal exponent digit fits in four bits. An extra byte covers
	// adjustment by the position of the leading significant digit.
	maxIndexDecimalExponentBytes = (document.MaxIndexDecimalBytes+1)/2 + 1
	maxIndexDecimalKeyBytes      = 5 + maxIndexDecimalExponentBytes + document.MaxIndexDecimalBytes
	maxIndexStringKeyBytes       = 2*document.MaxIndexStringBytes + 2
)

func appendIndexScalar(dst []byte, kind document.FieldType, value document.Scalar) ([]byte, error) {
	if err := value.Validate(kind); err != nil {
		return nil, err
	}
	switch kind {
	case document.StringField:
		// Zero is escaped; a double zero terminates the UTF-8 bytes.
		for i := range len(value.String) {
			c := value.String[i]
			dst = append(dst, c)
			if c == 0 {
				dst = append(dst, 0xff)
			}
		}
		return append(dst, 0, 0), nil
	case document.Int64Field:
		return binary.BigEndian.AppendUint64(dst, uint64(value.Int64)^(1<<63)), nil
	case document.Uint64Field:
		return binary.BigEndian.AppendUint64(dst, value.Uint64), nil
	case document.DoubleField:
		number := value.Double
		if number == 0 {
			number = 0 // Canonicalize negative zero.
		}
		bits := math.Float64bits(number)
		if bits>>63 != 0 {
			bits = ^bits
		} else {
			bits ^= 1 << 63
		}
		return binary.BigEndian.AppendUint64(dst, bits), nil
	case document.BoolField:
		if value.Bool {
			return append(dst, 1), nil
		}
		return append(dst, 0), nil
	case document.DateField:
		date := value.Date
		return binary.BigEndian.AppendUint32(dst, uint32(date.Year*10000+date.Month*100+date.Day)), nil
	case document.TimestampField:
		dst = binary.BigEndian.AppendUint64(dst, uint64(value.Timestamp.Seconds)^(1<<63))
		return binary.BigEndian.AppendUint32(dst, uint32(value.Timestamp.Nanos)), nil
	case document.DecimalField:
		return appendIndexDecimal(dst, value.Decimal)
	case document.NullField:
		return append(dst, 0), nil
	default:
		return nil, document.ErrInvalidArgument
	}
}

// indexScalarSize validates one encoded field and gives the offset of the next.
func indexScalarSize(input []byte, kind document.FieldType) (int, error) {
	switch kind {
	case document.StringField:
		end := bytes.Index(input, []byte{0, 0})
		if end >= 0 && end+2 <= maxIndexStringKeyBytes {
			text := unescapeIndexString(input[:end])
			if text != nil && len(text) <= document.MaxIndexStringBytes && utf8.Valid(text) {
				return end + 2, nil
			}
		}
	case document.Int64Field, document.Uint64Field:
		if len(input) >= 8 {
			return 8, nil
		}
	case document.DoubleField:
		if len(input) >= 8 {
			bits := binary.BigEndian.Uint64(input)
			if bits>>63 == 0 {
				bits = ^bits
			} else {
				bits ^= 1 << 63
			}
			value := math.Float64frombits(bits)
			if !math.IsNaN(value) && !math.IsInf(value, 0) && bits != 1<<63 {
				return 8, nil
			}
		}
	case document.BoolField:
		if len(input) >= 1 && input[0] <= 1 {
			return 1, nil
		}
	case document.NullField:
		if len(input) >= 1 && input[0] == 0 {
			return 1, nil
		}
	case document.DateField:
		if len(input) >= 4 {
			value := binary.BigEndian.Uint32(input[:4])
			date := document.Date{Year: int32(value / 10000), Month: int32(value / 100 % 100), Day: int32(value % 100)}
			if date.Validate() == nil {
				return 4, nil
			}
		}
	case document.TimestampField:
		if len(input) >= 12 {
			value := document.Timestamp{Seconds: int64(binary.BigEndian.Uint64(input) ^ (1 << 63)), Nanos: int32(binary.BigEndian.Uint32(input[8:]))}
			if value.Validate() == nil {
				return 12, nil
			}
		}
	case document.DecimalField:
		return indexDecimalSize(input)
	}
	return 0, errInvalidIndexKey
}

func unescapeIndexString(value []byte) []byte {
	text := make([]byte, 0, len(value))
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c == 0 {
			if i+1 == len(value) || value[i+1] != 0xff {
				return nil
			}
			i++
		}
		text = append(text, c)
	}
	return text
}

// Indexed decimals sort by sign, adjusted exponent, then significant digits.
// Complementing the negative payload reverses its order, including prefixes.
func appendIndexDecimal(dst []byte, value string) ([]byte, error) {
	negative, exponent, digits, err := document.IndexDecimalParts(value)
	if err != nil {
		return nil, err
	}
	if digits == "" {
		return append(dst, 1), nil
	}
	if negative {
		dst = append(dst, 0)
	} else {
		dst = append(dst, 2)
	}
	payloadStart := len(dst)
	dst = appendIndexDecimalExponent(dst, &exponent)
	dst = append(dst, digits...)
	dst = append(dst, 0)
	if negative {
		complementIndexBytes(dst[payloadStart:])
	}
	return dst, nil
}

func appendIndexDecimalExponent(dst []byte, exponent *big.Int) []byte {
	abs := exponent.Bytes()
	if exponent.Sign() >= 0 {
		dst = append(dst, 1)
		dst = binary.BigEndian.AppendUint16(dst, uint16(len(abs)))
		return append(dst, abs...)
	}
	dst = append(dst, 0)
	dst = binary.BigEndian.AppendUint16(dst, ^uint16(len(abs)))
	start := len(dst)
	dst = append(dst, abs...)
	complementIndexBytes(dst[start:])
	return dst
}

func complementIndexBytes(value []byte) {
	for i := range value {
		value[i] = ^value[i]
	}
}

func indexDecimalSize(input []byte) (int, error) {
	if len(input) == 0 || input[0] > 2 {
		return 0, errInvalidIndexKey
	}
	if input[0] == 1 {
		return 1, nil
	}
	if len(input) < 6 {
		return 0, errInvalidIndexKey
	}
	var digitMask byte
	if input[0] == 0 {
		digitMask = 0xff
	}
	exponentSign := input[1] ^ digitMask
	if exponentSign > 1 {
		return 0, errInvalidIndexKey
	}
	exponentMask := digitMask
	if exponentSign == 0 {
		exponentMask = ^exponentMask
	}
	exponentBytes := int(binary.BigEndian.Uint16(input[2:4]) ^ (uint16(exponentMask) * 0x0101))
	if exponentBytes > maxIndexDecimalExponentBytes || exponentBytes > len(input)-6 ||
		(exponentSign == 0 && exponentBytes == 0) ||
		(exponentBytes > 0 && input[4]^exponentMask == 0) {
		return 0, errInvalidIndexKey
	}
	digitsStart := 4 + exponentBytes
	digits := input[digitsStart:]
	end := bytes.IndexByte(digits, digitMask)
	if end <= 0 || end > document.MaxIndexDecimalBytes || digits[0]^digitMask == '0' || digits[end-1]^digitMask == '0' {
		return 0, errInvalidIndexKey
	}
	for _, digit := range digits[:end] {
		if digit^digitMask < '0' || digit^digitMask > '9' {
			return 0, errInvalidIndexKey
		}
	}
	return digitsStart + end + 1, nil
}
