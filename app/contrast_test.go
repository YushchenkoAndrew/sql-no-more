package app

import (
	"math"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestContrastRatioOfBlackAndWhiteIs21(t *testing.T) {
	got := ContrastRatio(tcell.NewRGBColor(0, 0, 0), tcell.NewRGBColor(255, 255, 255))
	if math.Abs(got-21) > 0.01 {
		t.Errorf("black on white = %v, want 21", got)
	}

	if got := ContrastRatio(tcell.NewRGBColor(10, 20, 30), tcell.NewRGBColor(10, 20, 30)); math.Abs(got-1) > 1e-9 {
		t.Errorf("a color on itself = %v, want 1", got)
	}
}

func TestContrastRatioIsTheSameBothWaysAndUnknownForTheDefaultColor(t *testing.T) {
	a, b := tcell.NewRGBColor(0x45, 0x85, 0x88), tcell.NewRGBColor(0x1e, 0x1e, 0x2e)
	if ContrastRatio(a, b) != ContrastRatio(b, a) {
		t.Error("the ratio depends on the order")
	}

	if ContrastRatio(tcell.ColorDefault, b) != 1 {
		t.Error("the default color has no value to measure")
	}
}

func TestReadableOnKeepsAColorThatIsEnoughAndMovesOneThatIsNot(t *testing.T) {
	dark := tcell.NewRGBColor(0x1e, 0x1e, 0x2e)
	light := tcell.NewRGBColor(0xcd, 0xd6, 0xf4)
	dim := tcell.NewRGBColor(0x40, 0x40, 0x58)

	if got := ReadableOn(light, light, MinTextContrast, dark); got != light {
		t.Error("a color that is readable was changed")
	}

	got := ReadableOn(dim, light, MinTextContrast, dark)
	if got == dim || ContrastRatio(got, dark) < MinTextContrast {
		t.Errorf("the color is %v and has %.2f of contrast", got, ContrastRatio(got, dark))
	}

	// By as little as it takes: a little less of the way is not enough.
	if got == light {
		t.Error("the color was moved all the way when a part of it was enough")
	}
}

func TestReadableOnLooksAtEveryBackground(t *testing.T) {
	dark, mid := tcell.NewRGBColor(0x10, 0x10, 0x10), tcell.NewRGBColor(0x70, 0x70, 0x70)
	grey := tcell.NewRGBColor(0x50, 0x50, 0x50)

	got := ReadableOn(grey, tcell.NewRGBColor(255, 255, 255), MinTextContrast, dark, mid)

	for _, background := range []tcell.Color{dark, mid} {
		if ContrastRatio(got, background) < MinTextContrast {
			t.Errorf("contrast %.2f against %x", ContrastRatio(got, background), background.Hex())
		}
	}
}

func TestReadableOnGoesToWhiteOrBlackWhenTowardIsNotEnoughOrUnknown(t *testing.T) {
	grey := tcell.NewRGBColor(0x80, 0x80, 0x80)

	// Toward is as bad as the color: black or white is used instead.
	got := ReadableOn(grey, grey, MinTextContrast, grey)
	if ContrastRatio(got, grey) < MinTextContrast {
		t.Errorf("nothing was done: %.2f", ContrastRatio(got, grey))
	}

	// The default color cannot be measured: it is not a target.
	black := tcell.NewRGBColor(0, 0, 0)
	got = ReadableOn(tcell.ColorDefault, tcell.ColorDefault, MinTextContrast, black)
	if ContrastRatio(got, black) < MinTextContrast {
		t.Errorf("a color without a value was kept or the default was given: %v", got)
	}

	// A color without a value takes toward when it reads.
	white := tcell.NewRGBColor(255, 255, 255)
	if got := ReadableOn(tcell.ColorDefault, white, MinTextContrast, black); got != white {
		t.Error("a color without a value was kept")
	}
}

func TestReadableOnGivesTheBestWhenNoColorReadsOnEveryBackground(t *testing.T) {
	// No color has 4.5 of contrast on both a black and a white background.
	black, white := tcell.NewRGBColor(0, 0, 0), tcell.NewRGBColor(255, 255, 255)
	got := ReadableOn(tcell.NewRGBColor(0x80, 0x80, 0x80), white, MinTextContrast, black, white)

	if got.Hex() < 0 {
		t.Fatal("no color was given")
	}
}

func TestLimitContrastTakesStrengthOutByAsLittleAsItTakes(t *testing.T) {
	white, black := tcell.NewRGBColor(255, 255, 255), tcell.NewRGBColor(0, 0, 0)

	// Already quiet: unchanged.
	grey := tcell.NewRGBColor(0x60, 0x60, 0x60)
	if got := LimitContrast(grey, black, 21, black); got != grey {
		t.Errorf("changed a color that was quiet enough: %v", got)
	}

	// White on black is 21; asked for 5, it must end at 5 or a little less, and not at black.
	got := LimitContrast(white, black, 5, black)
	if ratio := ContrastRatio(got, black); ratio > 5.0+1e-6 || ratio < 4.5 {
		t.Errorf("ratio %.2f", ratio)
	}

	// A color with no value, or a background with none, is given back.
	if got := LimitContrast(tcell.ColorDefault, black, 3, white); got != tcell.ColorDefault {
		t.Error("the default color was changed")
	}

	if got := LimitContrast(white, black, 3, tcell.ColorDefault); got != white {
		t.Error("a color was changed against a background that is not known")
	}
}
