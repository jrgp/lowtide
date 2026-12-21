//go:build js && wasm

package main

import (
	"log"

	"lowtide/internal/client"
)

func main() {
	if err := client.Run(); err != nil {
		log.Fatal(err)
	}
}
