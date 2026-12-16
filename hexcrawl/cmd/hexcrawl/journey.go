package main

import (
	"errors"
	"fmt"
	"io"
)

func runJourney(args []string, stdout, stderr io.Writer) int {
	fmt.Fprintln(stderr, "hexcrawl journey: not yet")
	return 2
}

func journeyOverlay(path string) (string, []string, error) { return "", nil, errors.New("not yet") }
