package web

import "embed"

//go:embed templates/*.html static/*
var AssetsFS embed.FS
