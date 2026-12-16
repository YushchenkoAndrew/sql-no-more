package app

import (
	"math"

	"github.com/gdamore/tcell/v2"
)

// MinTextContrast is the contrast that text needs against its background to be
// read without effort (WCAG AA for normal text).
const MinTextContrast = 4.5

// MutedTextContrast is the least contrast of text that is meant to stand back
// (the marks of NULL and of an empty string on the rows): it reads, and it is
// not as loud as the text. Under the cursor MinTextContrast is kept.
const MutedTextContrast = 3.5

// ContrastRatio is the contrast between two colors, from 1 (the same) to 21
// (black on white). A color that has no value (the default color of the
// terminal) cannot be measured and gives 1.
func ContrastRatio(a, b tcell.Color) float64 {
	first, second := a.Hex(), b.Hex()
	if first < 0 || second < 0 {
		return 1
	}

	la := relativeLuminance(float64(first>>16&0xff), float64(first>>8&0xff), float64(first&0xff))
	lb := relativeLuminance(float64(second>>16&0xff), float64(second>>8&0xff), float64(second&0xff))

	if la < lb {
		la, lb = lb, la
	}

	return contrastRatio(la, lb)
}

// ReadableOn keeps color as it is when it has at least minRatio of contrast
// against every one of the backgrounds. Otherwise it moves color toward the
// color toward, by as little as it takes. When toward itself is not enough (or
// has no value, like the default color of the terminal), it moves toward the
// near white or the near black, whichever one reads on all the backgrounds. If
// nothing reads on all of them, the one that reads best is given. A color
// without a value cannot be measured, so the first of those targets is used.
func ReadableOn(color, toward tcell.Color, minRatio float64, backgrounds ...tcell.Color) tcell.Color {
	worst := func(candidate tcell.Color) float64 {
		least := math.Inf(1)

		for _, background := range backgrounds {
			if background.Hex() >= 0 {
				least = math.Min(least, ContrastRatio(candidate, background))
			}
		}

		return least
	}

	enough := func(candidate tcell.Color) bool { return worst(candidate) >= minRatio }

	if color.Hex() >= 0 && enough(color) {
		return color
	}

	targets := make([]tcell.Color, 0, 3)
	if toward.Hex() >= 0 {
		targets = append(targets, toward)
	}

	targets = append(targets, readableLight, readableDark)

	var best tcell.Color

	bestRatio := -1.0

	for _, target := range targets {
		if !enough(target) {
			if ratio := worst(target); ratio > bestRatio {
				best, bestRatio = target, ratio
			}

			continue
		}

		if color.Hex() < 0 {
			return target
		}

		// The share is found by halving: the least that is enough.
		low, high := 0.0, 1.0
		for range 12 {
			middle := (low + high) / 2
			if enough(BlendColors(color, target, middle)) {
				high = middle
			} else {
				low = middle
			}
		}

		return BlendColors(color, target, high)
	}

	return best
}

var (
	readableLight = tcell.NewRGBColor(0xFA, 0xFB, 0xFF)
	readableDark  = tcell.NewRGBColor(0x10, 0x12, 0x1A)
)

// LimitContrast takes strength out of color, by mixing it toward the color
// toward, until it has no more than maxRatio of contrast against background; by
// as little as it takes. A color that is quiet enough already, or that cannot be
// measured, is given as it is.
func LimitContrast(color, toward tcell.Color, maxRatio float64, background tcell.Color) tcell.Color {
	if color.Hex() < 0 || toward.Hex() < 0 || background.Hex() < 0 || ContrastRatio(color, background) <= maxRatio {
		return color
	}

	low, high := 0.0, 1.0
	for range 12 {
		middle := (low + high) / 2
		if ContrastRatio(BlendColors(color, toward, middle), background) <= maxRatio {
			high = middle
		} else {
			low = middle
		}
	}

	return BlendColors(color, toward, high)
}
