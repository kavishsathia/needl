// Needl keeps the why of your code next to the code, in git notes.
package main

import (
	"os"

	"github.com/kavishsathia/needl/internal/cli"
)

func main() { os.Exit(cli.Main(os.Args[1:])) }
