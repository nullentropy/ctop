package main

import "strings"

type theme struct {
	Name    string
	Pal     float64 // selects the shader phosphor (see pal3 in shaders.go)
	Classic bool
	Light   bool
	Ramp    [3]string
	Tokens  map[string]string
	Shape   map[string]float64
}

// defaultTheme is the one a session starts in, as an index into the slice.
// The cmd-N shortcuts follow the slice order.
const defaultTheme = 0 // graphite

var themes = []theme{{
	Name: "graphite",
	Pal:  5,
	Ramp: [3]string{"#5b8cff", "#f5a524", "#f0525c"},
	Tokens: map[string]string{
		"bg": "#111317", "ink": "#e6e8ec", "inkDim": "#a0a6b1", "inkFaint": "#6c7380",
		"panel": "#1a1d23", "panelAlt": "#16191e", "panelInset": "#0e1013",
		"edge": "#2b3039", "edgeSoft": "#242830", "titlebar": "#16191e",
		"control": "#232730", "controlEdge": "#363c48", "accent": "#5b8cff",
		"warn": "#f5a524", "crit": "#f0525c",
	},
	Shape: map[string]float64{"radius.control": 5, "radius.popover": 7, "radius.panel": 8},
}, {
	Name: "deep",
	Pal:  6,
	Ramp: [3]string{"#4da8a0", "#d99a3c", "#e2494f"},
	Tokens: map[string]string{
		"bg": "#070b10", "ink": "#c7d5e2", "inkDim": "#6b8296", "inkFaint": "#3d4f5f",
		"panel": "#0d141c", "panelAlt": "#131d28", "panelInset": "#080e15",
		"edge": "#1c2836", "edgeSoft": "#141d27", "titlebar": "#101922",
		"control": "#172734", "controlEdge": "#41627d", "accent": "#4da8a0",
		"warn": "#d99a3c", "crit": "#e2494f",
	},
	Shape: map[string]float64{"radius.control": 6, "radius.popover": 8, "radius.panel": 9},
}, {
	Name: "lamp",
	Pal:  7,
	Ramp: [3]string{"#8aa551", "#e1a234", "#e55c2e"},
	Tokens: map[string]string{
		"bg": "#0a0703", "ink": "#e8d7bc", "inkDim": "#96795a", "inkFaint": "#5d4a36",
		"panel": "#150f07", "panelAlt": "#1d150a", "panelInset": "#100b05",
		"edge": "#332614", "edgeSoft": "#241b0f", "titlebar": "#1b1409",
		"control": "#251b0f", "controlEdge": "#614826", "accent": "#8aa551",
		"warn": "#e1a234", "crit": "#e55c2e",
	},
	Shape: map[string]float64{"radius.control": 9, "radius.popover": 11, "radius.panel": 12},
}, {
	Name: "harbour",
	Pal:  8,
	Ramp: [3]string{"#4a9cc4", "#80a5da", "#b85cff"},
	Tokens: map[string]string{
		"bg": "#04070c", "ink": "#cfe0f0", "inkDim": "#6f90ad", "inkFaint": "#42607d",
		"panel": "#08121e", "panelAlt": "#0c1928", "panelInset": "#050d16",
		"edge": "#173350", "edgeSoft": "#0f2338", "titlebar": "#0a1826",
		"control": "#132a42", "controlEdge": "#3272a6", "accent": "#4a9cc4",
		"warn": "#80a5da", "crit": "#b85cff",
	},
	Shape: map[string]float64{"radius.control": 5, "radius.popover": 7, "radius.panel": 8},
}, {
	Name: "ash",
	Pal:  9,
	Ramp: [3]string{"#6d988a", "#d4a45a", "#cd5349"},
	Tokens: map[string]string{
		"bg": "#0a0908", "ink": "#d4cec7", "inkDim": "#8c847b", "inkFaint": "#575049",
		"panel": "#14120f", "panelAlt": "#1b1815", "panelInset": "#0f0d0b",
		"edge": "#2b2721", "edgeSoft": "#1e1b17", "titlebar": "#181512",
		"control": "#232019", "controlEdge": "#5a5146", "accent": "#6d988a",
		"warn": "#d4a45a", "crit": "#cd5349",
	},
	Shape: map[string]float64{"radius.control": 1, "radius.popover": 2, "radius.panel": 2},
}, {
	Name:  "atrium",
	Pal:   10,
	Light: true,
	Ramp:  [3]string{"#1f5f9e", "#d97210", "#c9202b"},
	Tokens: map[string]string{
		"bg": "#eef1f5", "ink": "#151d27", "inkDim": "#4d6076", "inkFaint": "#8496aa",
		"panel": "#ffffff", "panelAlt": "#f4f7fa", "panelInset": "#f7f9fc",
		"edge": "#c6d2e0", "edgeSoft": "#dee6ef", "titlebar": "#ffffff",
		"control": "#ffffff", "controlEdge": "#a8bacd", "accent": "#d97210",
		"warn": "#b06a05", "crit": "#c9202b",
	},
	Shape: map[string]float64{"radius.control": 5, "radius.popover": 7, "radius.panel": 8},
}, {
	Name:  "dune",
	Pal:   11,
	Light: true,
	Ramp:  [3]string{"#1c6560", "#a1651d", "#ba322d"},
	Tokens: map[string]string{
		"bg": "#f7f3ec", "ink": "#1f1a13", "inkDim": "#6b6152", "inkFaint": "#9d9384",
		"panel": "#fffdf8", "panelAlt": "#f6f1e7", "panelInset": "#fbf8f2",
		"edge": "#d8cfbd", "edgeSoft": "#e8e1d3", "titlebar": "#fffdf8",
		"control": "#fffdf8", "controlEdge": "#bfb29a", "accent": "#1c6560",
		"warn": "#a1651d", "crit": "#ba322d",
	},
	Shape: map[string]float64{"radius.control": 7, "radius.popover": 9, "radius.panel": 10},
}, {
	Name:  "beacon",
	Pal:   12,
	Light: true,
	Ramp:  [3]string{"#0a6dd4", "#f0820a", "#db1624"},
	Tokens: map[string]string{
		"bg": "#edf3fb", "ink": "#0b1a2d", "inkDim": "#3a5d88", "inkFaint": "#7e9cc2",
		"panel": "#ffffff", "panelAlt": "#f1f7fd", "panelInset": "#f6f9fe",
		"edge": "#a9c6e6", "edgeSoft": "#cfe0f4", "titlebar": "#ffffff",
		"control": "#ffffff", "controlEdge": "#5f95d0", "accent": "#f0820a",
		"warn": "#d97400", "crit": "#db1624",
	},
	Shape: map[string]float64{"radius.control": 3, "radius.popover": 4, "radius.panel": 5},
}, {
	Name:    "phosphor",
	Pal:     0,
	Classic: true,
	Ramp:    [3]string{"#29ff8c", "#f2e64d", "#ff425c"},
	Tokens: map[string]string{
		"bg": "#04070600", "ink": "#b8f5cf", "inkDim": "#5fae83", "inkFaint": "#35704f",
		"panel": "#06120de6", "panelAlt": "#08160fe6", "panelInset": "#04100be6",
		"edge": "#144c33", "edgeSoft": "#0e3524", "titlebar": "#0a1d15",
		"control": "#0a1f16", "controlEdge": "#1a5c3d", "accent": "#29ff8c",
		"warn": "#f2e64d", "crit": "#ff4258",
	},
}, {
	Name:    "amber",
	Pal:     1,
	Classic: true,
	Ramp:    [3]string{"#ffb83d", "#ff7a1f", "#ff3829"},
	Tokens: map[string]string{
		"bg": "#07050200", "ink": "#ffdcab", "inkDim": "#b98a4e", "inkFaint": "#7a5a30",
		"panel": "#150e04e6", "panelAlt": "#180f05e6", "panelInset": "#100a03e6",
		"edge": "#5a3c12", "edgeSoft": "#3d280c", "titlebar": "#201505",
		"control": "#221606", "controlEdge": "#6b480f", "accent": "#ffb340",
		"warn": "#ff7a1f", "crit": "#ff3829",
	},
}, {
	Name:    "ice",
	Pal:     2,
	Classic: true,
	Ramp:    [3]string{"#42f0ff", "#4d8cff", "#b85cff"},
	Tokens: map[string]string{
		"bg": "#03060b00", "ink": "#c2e6ff", "inkDim": "#6d9dc4", "inkFaint": "#426a8a",
		"panel": "#071322e6", "panelAlt": "#08172ae6", "panelInset": "#05101ce6",
		"edge": "#14456e", "edgeSoft": "#0e3050", "titlebar": "#0a1e33",
		"control": "#0b2138", "controlEdge": "#1b5a8c", "accent": "#3ff0ff",
		"warn": "#4d8cff", "crit": "#b85cff",
	},
}, {
	Name:    "vaporwave",
	Pal:     3,
	Classic: true,
	Ramp:    [3]string{"#00ccff", "#ba66ff", "#ff3da6"},
	Tokens: map[string]string{
		"bg": "#0a041800", "ink": "#ffd9f4", "inkDim": "#b98fd8", "inkFaint": "#7d5aa0",
		"panel": "#170a2ed4", "panelAlt": "#1c0d36d4", "panelInset": "#120823d4",
		"edge": "#6b2a8f", "edgeSoft": "#43195c", "titlebar": "#24103d",
		"control": "#26113f", "controlEdge": "#8f3ab5", "accent": "#00ccff",
		"warn": "#b967ff", "crit": "#ff3ea5",
	},
}, {
	Name:    "runner",
	Pal:     4,
	Classic: true,
	Light:   true,
	Ramp:    [3]string{"#ffb200", "#ff6a00", "#d10a22"},
	Tokens: map[string]string{
		"bg": "#eef1f400", "ink": "#12181d", "inkDim": "#57646f", "inkFaint": "#8d9ca8",
		"panel": "#f0f3f6e6", "panelAlt": "#e8edf1e6", "panelInset": "#e2e8ede6",
		"edge": "#c3ced6", "edgeSoft": "#d8e0e6", "titlebar": "#ffffff",
		"control": "#ffffff", "controlEdge": "#bcc8d1", "accent": "#1b232a",
		"warn": "#d95f00", "crit": "#d10a22",
	},
}}

var classicShape = map[string]float64{"radius.control": 4, "radius.popover": 6, "radius.panel": 8}

var baseMetrics = map[string]float64{
	"control.height":     26,
	"control.padX":       10,
	"row.height":         24,
	"table.headerHeight": 26,
	"table.cellPadX":     8,
	"checkbox.size":      14,
	"dialog.titleHeight": 40,
	"space.pad":          7,
	"space.gap":          7,
	"focus.ring":         2,
}

func metricsFor(t theme) map[string]float64 {
	shape := t.Shape
	if t.Classic {
		shape = classicShape
	}
	m := make(map[string]float64, len(baseMetrics)+len(shape))
	for k, v := range baseMetrics {
		m[k] = v
	}
	for k, v := range shape {
		m[k] = v
	}
	return m
}

func panelRadius(t theme) float64 { return metricsFor(t)["radius.panel"] }

func themeNames() []string {
	out := make([]string, len(themes))
	for i, t := range themes {
		out[i] = t.Name
	}
	return out
}

func themeIndex(name string) (int, bool) {
	for i, t := range themes {
		if strings.EqualFold(t.Name, name) {
			return i, true
		}
	}
	return defaultTheme, false
}
