// Command sasekctl checks a vault directory before it is deployed.
//
//	sasekctl check <vault dir>
package main

import (
	"fmt"
	"os"

	"github.com/lioilsources/promoclown/internal/sasek/policy"
)

func main() {
	if len(os.Args) != 3 || os.Args[1] != "check" {
		fmt.Fprintln(os.Stderr, "usage: sasekctl check <vault dir>")
		os.Exit(2)
	}
	dir := os.Args[2]
	p, err := policy.Load(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, g := range p.Grants {
		fmt.Printf("%s: %s\n", g.ID, g)
	}
	names, err := policy.SecretNames(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, m := range p.MissingSecrets(names) {
		fmt.Println("chybí tajemství:", m)
	}
}
