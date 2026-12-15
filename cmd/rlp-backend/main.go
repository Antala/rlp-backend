// Command rlp-backend receives uploads from rlp-app phones and writes snapshots in the app's export format.
package main

import (
	"fmt"
	"io"
	"os"
)

const usage = `usage: rlp-backend <command>

No commands yet.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

func run(arguments []string, output io.Writer) int {
	fmt.Fprint(output, usage)
	return 2
}
