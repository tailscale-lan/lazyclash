package main

import (
	"os"

	"github.com/nelvko/lazyclash/internal/cli"
)

func main() { os.Exit(cli.Run("", "", os.Args[1:])) }
