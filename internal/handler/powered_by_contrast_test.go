package handler

import (
	"math"
	"regexp"
	"strconv"
	"testing"
)

func wcagContrast(a, b string) float64 {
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

// "Powered by BookMeet" on the guest pages is readable in both themes: at least 4.5:1 on
// the page colour, read from the skin itself so a later colour change is caught.
func TestPoweredBy_guestPageContrast(t *testing.T) {
	find := func(re string) string {
		t.Helper()
		m := regexp.MustCompile(re).FindStringSubmatch(bookmeetSkinHTML)
		if m == nil {
			t.Fatalf("not found in the skin: %s", re)
		}
		return m[1]
	}
	dark := [2]string{
		find(`\.bm-scene \.powered-by select\{color:(#[0-9a-f]{6})\}`),
		find(`html body\.bm-scene\{color-scheme:dark;background:(#[0-9a-f]{6})`),
	}
	light := [2]string{
		find(`data-bm-theme="light"\] body\.bm-scene \.powered-by select\{color:(#[0-9a-f]{6})\}`),
		find(`data-bm-theme="light"\] body\.bm-scene\{background:(#[0-9a-f]{6})`),
	}
	// The bigger Free line (step 2b) has its own colours.
	bigDark := [2]string{find(`\.bm-scene \.powered-by a\.bm-powered-big\{color:(#[0-9a-f]{6});`), dark[1]}
	bigLight := [2]string{find(`data-bm-theme="light"\] body\.bm-scene \.powered-by a\.bm-powered-big\{color:(#[0-9a-f]{6});`), light[1]}
	for name, c := range map[string][2]string{"dark": dark, "light": light, "big, dark": bigDark, "big, light": bigLight} {
		if r := wcagContrast(c[0], c[1]); r < 4.5 {
			t.Errorf("%s: %s on %s = %.2f:1; want at least 4.5", name, c[0], c[1], r)
		}
	}
}
