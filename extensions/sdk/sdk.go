// Package sdk holds what the author of an extension gets: the types, the
// schema of quack.json and a template.
package sdk

import "embed"

//go:embed quack.d.ts globals.d.ts manifest.schema.json
var Types embed.FS

//go:embed all:template
var Template embed.FS
