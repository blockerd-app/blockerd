package web

import "embed"

// Dist holds the production React build (run `npm run build` in ./web first).
//
//go:embed all:dist
var Dist embed.FS
