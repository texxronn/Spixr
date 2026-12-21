package scan

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// naturalCompare compares two strings using a natural, case-insensitive order.
//
// Runs of ASCII digits are compared by numeric value without converting them
// to integers, so arbitrarily long digit runs cannot overflow. When two digit
// runs have the same numeric value, the run with fewer leading zeros sorts
// first (for example "img2" sorts before "img02"). Non-digit runes are compared
// case-insensitively. If the case-insensitive natural keys are equal, the raw
// byte order of the original strings is used as a final tie-break, which makes
// the comparison a deterministic total order.
//
// The result is -1 if a < b, 0 if a == b, and +1 if a > b.
func naturalCompare(a, b string) int {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		ca, cb := a[i], b[j]
		if isASCIIDigit(ca) && isASCIIDigit(cb) {
			iEnd := i + 1
			for iEnd < len(a) && isASCIIDigit(a[iEnd]) {
				iEnd++
			}
			jEnd := j + 1
			for jEnd < len(b) && isASCIIDigit(b[jEnd]) {
				jEnd++
			}
			if c := compareDigitRuns(a[i:iEnd], b[j:jEnd]); c != 0 {
				return c
			}
			i, j = iEnd, jEnd
			continue
		}

		ra, sizeA := utf8.DecodeRuneInString(a[i:])
		rb, sizeB := utf8.DecodeRuneInString(b[j:])
		la, lb := unicode.ToLower(ra), unicode.ToLower(rb)
		if la != lb {
			if la < lb {
				return -1
			}
			return 1
		}
		i += sizeA
		j += sizeB
	}

	switch {
	case i < len(a):
		return 1
	case j < len(b):
		return -1
	}

	// Case-insensitive natural keys are equal. Refine by raw byte order so
	// that differently cased strings still have a deterministic total order.
	return strings.Compare(a, b)
}

// compareDigitRuns compares two non-empty runs of ASCII digits by numeric
// value, breaking ties by the number of leading zeros (fewer zeros first).
// It works on the digit strings directly and never converts to an integer.
func compareDigitRuns(a, b string) int {
	ta := strings.TrimLeft(a, "0")
	tb := strings.TrimLeft(b, "0")

	// Longer trimmed run means a larger numeric value.
	if len(ta) != len(tb) {
		if len(ta) < len(tb) {
			return -1
		}
		return 1
	}
	if ta != tb {
		if ta < tb {
			return -1
		}
		return 1
	}

	// Same numeric value: fewer leading zeros sort first.
	za, zb := len(a)-len(ta), len(b)-len(tb)
	if za != zb {
		if za < zb {
			return -1
		}
		return 1
	}
	return 0
}

func isASCIIDigit(c byte) bool {
	return c >= '0' && c <= '9'
}
