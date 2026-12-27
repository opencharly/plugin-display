// Command serve runs the plugin as a process of its own, on the descriptors core hands it (D-PROTO-2).
package main

import (
	"log"
	"os"

	display "github.com/opencharly/plugin-display"
	"github.com/opencharly/spec/transport"
)

func main() {
	// Core starts a plugin without an environment (D-PROTO-2). The one program this plugin runs on charly's host,
	// tesseract, comes from the packages its candy declares, and a system package puts its programs here.
	if err := os.Setenv("PATH", "/usr/local/bin:/usr/bin:/bin"); err != nil {
		log.Fatal(err)
	}
	transport.Serve(display.NewServer())
}
