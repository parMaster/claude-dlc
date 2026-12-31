package main

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// agterm gives its colors only to the pages that it shows. TaskHub in agterm hands them on, and a device gets them from here.
const themeFile = "theme.json"

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// theme holds the colors of agterm by the names of its CSS variables, without the "--agterm-".
type theme map[string]string

func themeNames() []string {
	const palette = 16
	names := []string{"background", "foreground"}
	for i := range palette {
		names = append(names, "color-"+strconv.Itoa(i))
	}
	return names
}

// complete reports whether every color is there. Only then does it reach a page, so nothing else can become CSS.
func (t theme) complete() bool {
	for _, name := range themeNames() {
		if !hexColor.MatchString(t[name]) {
			return false
		}
	}
	return true
}

func saveTheme(t theme) error {
	if !t.complete() {
		return badRequestError("these are not the colors of a theme")
	}
	return writeJSON(themeFile, t)
}

// themeCSS sets the variables of agterm for a page outside of it. It is empty while the colors are not known,
// and the pages then use a gray of their own.
func themeCSS() string {
	var t theme
	if !readJSON(themeFile, &t) || !t.complete() {
		return ""
	}
	scheme := "light"
	if luminance(t["background"]) < luminance(t["foreground"]) {
		scheme = "dark"
	}
	var css strings.Builder
	// it goes before the page's own ":root", which must not win
	css.WriteString("html:root { color-scheme: " + scheme + ";")
	for _, name := range themeNames() {
		css.WriteString(" --agterm-" + name + ": " + t[name] + ";")
	}
	css.WriteString(" }")
	return css.String()
}

// luminance is how bright a "#rrggbb" color looks, from 0 to 1.
func luminance(color string) float64 {
	const gamma, brightest = 2.2, 255
	sum := 0.0
	for i, weight := range []float64{0.2126, 0.7152, 0.0722} {
		part, _ := strconv.ParseUint(color[1+2*i:3+2*i], 16, 8) //nolint:errcheck // the color was checked
		sum += weight * math.Pow(float64(part)/brightest, gamma)
	}
	return sum
}
