// Package web embeds the single-page UI so the app ships as one binary.
package web

import "embed"

//go:embed static
var FS embed.FS
