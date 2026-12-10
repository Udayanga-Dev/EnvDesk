package main

import (
	"fmt"
	"runtime"
)

var (
	version = "dev"
	commit  = "unknown"
)

func main() {
	fmt.Printf("envdesk %s (%s) %s/%s · MIT\n", version, commit, runtime.GOOS, runtime.GOARCH)
}
