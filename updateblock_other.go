//go:build !windows

package main

import (
	"fmt"
	"os"
	"strings"
)

func showUpdateInProgress(version string) {
	message := "AlceaMesh is being updated"
	if target := strings.TrimSpace(version); target != "" {
		message += " to " + target
	}
	fmt.Fprintln(os.Stderr, message+": the installer is running, the app will start again by itself")
}
