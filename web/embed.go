package web

import "embed"

// StaticFiles holds the embedded mobile-first viewer assets.
//
//go:embed static/*
var StaticFiles embed.FS
