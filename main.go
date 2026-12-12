// ShellGrip is a native terminal workspace.
package main

import (
	_ "embed"

	"shellgrip/internal/app"
)

//go:embed mygo.json
var manifest []byte

func main() {
	app.Run(manifest)
}
