//go:build !windows

package main

func attachKillOnClose()                   {}
func hardenFile(string)                    {}
func openBrowserOnce(dataRoot, url string) {}
