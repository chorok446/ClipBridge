// ClipBridge.app owns this helper. Control messages travel through inherited pipes.
package main

import (
	"clipbridge/core"
	"encoding/json"
	"os"
)

func main() {
	core.English = os.Getenv("CLIPBRIDGE_LANG") == "en"
	out := json.NewEncoder(os.Stdout)
	d := core.NewDesktop(func(e core.Event) {
		if out.Encode(e) != nil {
			os.Exit(1)
		}
	})
	in := json.NewDecoder(os.Stdin)
	for {
		var c core.Command
		if in.Decode(&c) != nil {
			return
		}
		d.Do(c)
	}
}
