// Command shardpilot is the ShardPilot developer CLI.
//
// `shardpilot check` says which of the things that are the same in every game
// arrive from yours. `shardpilot symbols upload` and `shardpilot symbols
// missing` upload debug symbol files and list the ones that your crashes
// needed and did not find. `shardpilot releases register` registers a deployed
// build from CI. `shardpilot help` lists the commands.
package main

import (
	"os"

	"github.com/shardpilot/shardpilot-cli/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.LookupEnv, os.Stdout, os.Stderr))
}
