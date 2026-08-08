// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.

package main

import (
	"os"

	"github.com/andngu/wcl-cli/internal/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		os.Exit(cli.ExitCode(err))
	}
}
