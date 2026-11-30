package main

import (
	"os"

	"github.com/jcstrong/hearth/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
