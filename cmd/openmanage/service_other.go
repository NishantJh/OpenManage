//go:build !windows

package main

import (
	"fmt"
	"io"
)

func runServiceCommand(args []string, _, stderr io.Writer) (bool, int) {
	_, ok, err := parseServiceArgs(args)
	if !ok {
		return false, 0
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return true, 2
	}
	fmt.Fprintln(stderr, "The OpenManage service is only available on Windows.")
	return true, 1
}
