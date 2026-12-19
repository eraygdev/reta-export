package main

import (
	"errors"
	"fmt"
	"os"

	retaexport "github.com/eraygdev/reta-export"
)

func main() {
	err := retaexport.Run(os.Args[1:])
	if err == nil {
		os.Exit(0)
	}
	var exitCoder retaexport.ExitCoder
	if errors.As(err, &exitCoder) {
		if msg := exitCoder.Error(); msg != "" {
			fmt.Fprintf(os.Stderr, "Error: %s\n", msg)
		}
		os.Exit(exitCoder.ExitCode())
	}
	fmt.Fprintf(os.Stderr, "Error: %s\n", err.Error())
	os.Exit(1)
}
