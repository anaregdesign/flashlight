package document

import (
	"fmt"
	"math"
	"math/big"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/protobuf/types/known/timestamppb"
)

type Date struct {
	Year  int32
	Month int32
	Day   int32
}

func (d Date) Validate() error {
	if d.Year < 1 || d.Year > 9999 || d.Month < 1 || d.Month > 12 || d.Day < 1 || d.Day > 31 {
		return ErrInvalidArgument
	}
	day := time.Date(int(d.Year), time.Month(d.Month), int(d.Day), 0, 0, 0, 0, time.UTC)
	if day.Day() != int(d.Day) {
		return ErrInvalidArgument
	}
	return nil
}

type Timestamp struct {
	Seconds int64
	Nanos   int32
}

func (t Timestamp) Validate() error {
	if err := (&timestamppb.Timestamp{Seconds: t.Seconds, Nanos: t.Nanos}).CheckValid(); err != nil {
		return fmt.Errorf("invalid timestamp: %w", ErrInvalidArgument)
	}
	return nil
}

type Scalar struct {
	Type      FieldType
	String    string
	Int64     int64
	Uint64    uint64
	Double    float64
	Bool      bool
	Date      Date
	Timestamp Timestamp
	Decimal   string
}

func (s Scalar) Validate(field FieldType) error {
	if s.Type != field || !field.valid() {
		return fmt.Errorf("expected %s query operand: %w", field, ErrInvalidArgument)
	}
	switch field {
	case StringField:
		if !utf8.ValidString(s.String) {
			return ErrInvalidArgument
		}
		if len(s.String) > MaxIndexStringBytes {
			return fmt.Errorf("index value exceeds %d string bytes: %w", MaxIndexStringBytes, ErrResourceLimit)
		}
	case DoubleField:
		if math.IsInf(s.Double, 0) || math.IsNaN(s.Double) {
			return ErrInvalidArgument
		}
	case DateField:
		return s.Date.Validate()
	case TimestampField:
		return s.Timestamp.Validate()
	case DecimalField:
		if len(s.Decimal) > MaxIndexDecimalBytes {
			return fmt.Errorf("index value exceeds %d decimal bytes: %w", MaxIndexDecimalBytes, ErrResourceLimit)
		}
		return ValidateDecimal(s.Decimal)
	}
	return nil
}

type decimalLiteral struct {
	negative bool
	integer  string
	fraction string
	exponent string
}

// ValidateDecimal accepts JSON number syntax without interpreting or rounding its value.
func ValidateDecimal(value string) error {
	_, err := splitDecimal(value)
	return err
}

// IndexDecimalParts returns the sign, adjusted base-10 exponent, and significant
// digits used to order an indexed decimal. An empty digit string represents zero.
func IndexDecimalParts(value string) (negative bool, exponent big.Int, digits string, err error) {
	if len(value) > MaxIndexDecimalBytes {
		return false, exponent, "", ErrResourceLimit
	}
	literal, err := splitDecimal(value)
	if err != nil {
		return false, exponent, "", err
	}
	coefficient := literal.integer + literal.fraction
	significant := strings.TrimLeft(coefficient, "0")
	if significant == "" {
		return false, exponent, "", nil
	}
	if literal.exponent != "" {
		exponent.SetString(literal.exponent, 10)
	}
	leadingZeroes := len(coefficient) - len(significant)
	exponent.Add(&exponent, big.NewInt(int64(len(literal.integer)-leadingZeroes-1)))
	return literal.negative, exponent, strings.TrimRight(significant, "0"), nil
}

func splitDecimal(value string) (decimalLiteral, error) {
	var literal decimalLiteral
	if strings.HasPrefix(value, "-") {
		literal.negative = true
		value = value[1:]
	}
	literal.integer, value = decimalDigits(value)
	if literal.integer == "" || len(literal.integer) > 1 && literal.integer[0] == '0' {
		return decimalLiteral{}, ErrInvalidArgument
	}
	if strings.HasPrefix(value, ".") {
		literal.fraction, value = decimalDigits(value[1:])
		if literal.fraction == "" {
			return decimalLiteral{}, ErrInvalidArgument
		}
	}
	if len(value) != 0 && (value[0] == 'e' || value[0] == 'E') {
		exponent := value[1:]
		unsigned := exponent
		if len(unsigned) != 0 && (unsigned[0] == '+' || unsigned[0] == '-') {
			unsigned = unsigned[1:]
		}
		digits, rest := decimalDigits(unsigned)
		if digits == "" || rest != "" {
			return decimalLiteral{}, ErrInvalidArgument
		}
		literal.exponent = exponent
		value = ""
	}
	if value != "" {
		return decimalLiteral{}, ErrInvalidArgument
	}
	return literal, nil
}

func decimalDigits(value string) (digits, rest string) {
	end := 0
	for end < len(value) && value[end] >= '0' && value[end] <= '9' {
		end++
	}
	return value[:end], value[end:]
}
