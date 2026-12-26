//go:build !tools

package main

// Without its helper tools inside, Phonecrew looks for them beside itself and on
// the PATH.
var (
	toolsInside []byte
	toolsID     string
)
