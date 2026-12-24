package cli

import _ "embed"

// Guide is what `needl guide` prints.
//
//go:embed guide.md
var Guide string
