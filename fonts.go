package main

import (
	_ "embed"
	"encoding/base64"

	caution "github.com/nullentropy/caution"
)

//go:embed assets/fonts/Inter.ttf
var interFont []byte

//go:embed assets/fonts/JetBrainsMono.ttf
var monoFont []byte

func fontURI(b []byte) string { return "data:font/ttf;base64," + base64.StdEncoding.EncodeToString(b) }

var (
	interURI = fontURI(interFont)
	monoURI  = fontURI(monoFont)
)

func useFonts(s *caution.Session) {
	s.AddFont("Inter", interURI)
	s.AddFont("JetBrains Mono", monoURI)
	s.SetFonts("Inter", "JetBrains Mono")
}
