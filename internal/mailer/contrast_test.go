package mailer

import (
	"math"
	"strconv"
	"testing"
)

// contrast is the WCAG 2 contrast ratio of two #rrggbb colours.
func contrast(a, b string) float64 {
	lum := func(hex string) float64 {
		ch := func(i int) float64 {
			v, _ := strconv.ParseUint(hex[i:i+2], 16, 8)
			c := float64(v) / 255
			if c <= 0.03928 {
				return c / 12.92
			}
			return math.Pow((c+0.055)/1.055, 2.4)
		}
		return 0.2126*ch(1) + 0.7152*ch(3) + 0.0722*ch(5)
	}
	l1, l2 := lum(a), lum(b)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

// "Powered by BookMeet" under every email is readable: 4.5:1 on the email's page colour.
func TestPoweredBy_emailContrast(t *testing.T) {
	for _, fg := range []string{"#52525b", "#3f3f46"} {
		if r := contrast(fg, "#f4f4f5"); r < 4.5 {
			t.Errorf("%s on #f4f4f5 = %.2f:1; want at least 4.5", fg, r)
		}
	}
}
