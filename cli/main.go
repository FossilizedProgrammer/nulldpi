// Command nulldpi is the command-line front end. The implementation lives in
// internal/cli so the desktop app can run the same commands in-process and ship
// as a single binary.
package main

import (
	"os"

	"nulldpi/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
