//go:build tools

package main

import _ "embed"

// Phonecrew for Windows and Linux is one file, with its helper tools inside. See
// release/build-others.sh, which makes both files.
var (
	//go:embed dist/tools.tar.gz
	toolsInside []byte
	//go:embed dist/tools.id
	toolsID string
)
