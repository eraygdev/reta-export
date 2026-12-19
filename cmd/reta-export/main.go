package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	retaexport "github.com/eraygdev/reta-export"
)

func main() {
	invokedName := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	var err error
	if strings.HasPrefix(invokedName, "export-") {
		err = retaexport.RunInvocation(invokedName, os.Args[1:])
	} else {
		err = retaexport.Run(os.Args[1:])
	}
	if err == nil {
		os.Exit(retaexport.ExitOK)
	}
	var cliErr *retaexport.CLIError
	if errors.As(err, &cliErr) {
		if !cliErr.Reported {
			if msg := cliErr.Error(); msg != "" {
				fmt.Fprintf(os.Stderr, "Error: %s\n", msg)
			}
		}
		os.Exit(cliErr.ExitCode())
	}
	var exitCoder retaexport.ExitCoder
	if errors.As(err, &exitCoder) {
		if msg := exitCoder.Error(); msg != "" {
			fmt.Fprintf(os.Stderr, "Error: %s\n", msg)
		}
		os.Exit(exitCoder.ExitCode())
	}
	fmt.Fprintf(os.Stderr, "Error: %s\n", err.Error())
	os.Exit(retaexport.ExitFailure)
}
