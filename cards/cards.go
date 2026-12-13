// Package cards holds the card definitions as data files. They're compiled
// into the program with go:embed, so the server and client binaries carry
// them without needing the files on disk.
package cards

import (
	"bytes"
	_ "embed"

	"cardgame/engine"
)

//go:embed core.json
var coreJSON []byte

// Core loads the core card set.
func Core() (map[string]*engine.CardDef, error) {
	return engine.LoadCards(bytes.NewReader(coreJSON))
}
