// Faadb downloads FAA aircraft registrations and searches them from the command line or over HTTP.
package main

import "github.com/pierow2k/faadb/cmd"

// main dispatches the CLI and lets it set the process exit status.
func main() {
	cmd.Execute()
}
