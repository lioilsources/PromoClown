// Package stickers holds the static 2D faces, rendered by render.sh from
// assets/sasek.
package stickers

import "embed"

//go:embed *.webp
var files embed.FS

// WebP returns a face by its state name; unknown names are a programming error.
func WebP(state string) []byte {
	raw, err := files.ReadFile(state + ".webp")
	if err != nil {
		panic(err)
	}
	return raw
}
