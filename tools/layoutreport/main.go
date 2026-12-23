// Command layoutreport prints, as JSON, where the client draws its main controls for each
// CSS viewport given as WIDTHxHEIGHT arguments.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"lowtide/internal/client"
)

func main() {
	out := map[string]any{}
	for _, arg := range os.Args[1:] {
		var w, h int
		if _, err := fmt.Sscanf(arg, "%dx%d", &w, &h); err != nil || w <= 0 || h <= 0 {
			fmt.Fprintf(os.Stderr, "layoutreport: %q is not WIDTHxHEIGHT\n", arg)
			os.Exit(2)
		}
		out[arg] = client.LayoutReport(w, h)
	}
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		fmt.Fprintln(os.Stderr, "layoutreport:", err)
		os.Exit(1)
	}
}
