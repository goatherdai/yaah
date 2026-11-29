// Package banner provides the figlet + lolcat startup banner shared
// between the CLI REPL and the TUI.
//
// The rainbow coloring algorithm is vendored from
// github.com/flaviocopes/gololcat (which is package main and not
// importable as a library).
package banner

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"strings"

	"github.com/goatherdai/yaah/internal/termcolor"
	"github.com/lsferreira42/figlet-go/figlet"
)

const Title = "yaah"

var taglines = []string{
	"Everything is better with goats",
	"The prompting will continue until morale improves",
	"This call may be recorded for quality assurance",
	"For agents by agents",
	"A pretty fine day for a yaah",
	"Hallucinations sold separately",
	"I'm sorry Dave, I can't do that",
	"It's a feature, not a bug",
	"No vendors, no masters",
	"Your vibe attracts your tribe",
	"Keep it simple, keep it stupid",
	"I reason, therefore I am",
	"Implement",
	"You should know this by now",
	"Works on my machine",
	"Consilium vexāre 🪄",
	"I train on your vibes",
	"Forward, always",
	"Yet another agent harness",
	"Never gonna give you up",
	"Hold my beer",
	"Your prompt, your rules",
	"Born to run, built to yaah",
	"yaah yaah yaah!!!",
}

var fonts = []string{
	"standard",
	"slant",
	"small",
	"mini",
	"lean",
	"digital",
	"larry3d",
	"rounded",
}

// lolcatRGB maps a character index to an RGB triple using the same
// sine-wave algorithm as gololcat / the original lolcat.
// LolcatRGB maps a character index to a rainbow RGB triple (same algorithm
// used by Lolcat). Useful for consumers that need to apply their own color
// markup (e.g. tview color tags instead of ANSI escape codes).
func LolcatRGB(i int) (int, int, int) {
	f := 0.1
	r := int(math.Sin(f*float64(i)+0)*255 + 255)
	g := int(math.Sin(f*float64(i)+2*math.Pi/3)*255 + 255)
	b := int(math.Sin(f*float64(i)+4*math.Pi/3)*255 + 255)
	if r > 255 {
		r = 255
	}
	if g > 255 {
		g = 255
	}
	if b > 255 {
		b = 255
	}
	return r, g, b
}

// Lolcat applies lolcat rainbow coloring to arbitrary ASCII art text.
// Each character receives an RGB color from the sine-wave algorithm.
// Respects the NO_COLOR environment variable.
func Lolcat(art string) string {
	lines := strings.Split(art, "\n")
	noColor := !termcolor.Enabled(os.Stdout)

	var b strings.Builder
	charIdx := 0
	for _, line := range lines {
		for _, r := range line {
			if noColor {
				b.WriteRune(r)
			} else {
				cr, cg, cb := LolcatRGB(charIdx)
				fmt.Fprintf(&b, "\033[38;2;%d;%d;%dm%c\033[0m", cr, cg, cb, r)
			}
			charIdx++
		}
		b.WriteString("\n")
	}
	return b.String()
}

// Generate renders "yaah" as figlet ASCII art with lolcat rainbow
// coloring, followed by the tagline and subtitle. Picks a random
// font from the curated list on each call. Returns the styled
// banner string and its line count. Falls back to plain "yaah" if
// figlet fails. Respects the NO_COLOR environment variable.
func Generate() (string, int) {
	font := "fonts/" + fonts[rand.IntN(len(fonts))]
	art, err := figlet.Render(Title, figlet.WithFont(font))
	if err != nil || strings.TrimSpace(art) == "" {
		art, err = figlet.Render(Title, figlet.WithFont("fonts/standard"))
		if err != nil || strings.TrimSpace(art) == "" {
			return Title, 1
		}
	}

	lines := strings.Split(strings.TrimRight(art, "\n"), "\n")
	noColor := !termcolor.Enabled(os.Stdout)

	dim := "\033[2m"
	reset := "\033[0m"
	if noColor {
		dim, reset = "", ""
	}

	var b strings.Builder
	if noColor {
		b.WriteString(art)
	} else {
		b.WriteString(Lolcat(art))
	}

	b.WriteString("\n")
	b.WriteString(dim)
	b.WriteString(taglines[rand.IntN(len(taglines))])
	b.WriteString(reset)

	return b.String(), len(lines) + 3
}

// GeneratePlain renders "yaah" as plain figlet ASCII art (no ANSI coloring)
// plus a random tagline. Returns the art, the tagline, and the line count.
//
// Use this when you need to apply your own color markup (e.g. tview color
// tags) instead of ANSI escape codes — call LolcatRGB for each character
// index to get the same rainbow gradient.
func GeneratePlain() (art string, tagline string, lineCount int) {
	font := "fonts/" + fonts[rand.IntN(len(fonts))]
	art, err := figlet.Render(Title, figlet.WithFont(font))
	if err != nil || strings.TrimSpace(art) == "" {
		art, err = figlet.Render(Title, figlet.WithFont("fonts/standard"))
		if err != nil || strings.TrimSpace(art) == "" {
			return Title, "", 1
		}
	}

	lines := strings.Split(strings.TrimRight(art, "\n"), "\n")
	tagline = taglines[rand.IntN(len(taglines))]
	return art, tagline, len(lines) + 3
}

// Render returns the full CLI startup banner: figlet art with subtitle,
// a dim version line, and trailing blank lines. Respects NO_COLOR.
func Render(version string) string {
	art, _ := Generate()

	dim := "\033[2m"
	reset := "\033[0m"
	if !termcolor.Enabled(os.Stdout) {
		dim, reset = "", ""
	}

	var b strings.Builder
	b.WriteString("\n")
	b.WriteString(art)
	b.WriteString("\n\n")
	b.WriteString("  ")
	b.WriteString(dim)
	b.WriteString(version)
	b.WriteString(reset)
	b.WriteString("\n\n")
	return b.String()
}
