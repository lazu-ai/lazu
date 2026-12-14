// Package makerorder shares the console's default maker ranking with Go.
package makerorder

import (
	_ "embed"
	"encoding/json"
)

//go:embed default.json
var data []byte

// Default returns a fresh copy of the shipped order for each consumer.
func Default() []string {
	var keys []string
	if err := json.Unmarshal(data, &keys); err != nil {
		panic("makerorder/default.json: " + err.Error())
	}
	return keys
}
