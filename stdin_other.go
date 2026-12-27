//go:build !unix

package main

func stdinIsTerminal() bool {
	return false
}
