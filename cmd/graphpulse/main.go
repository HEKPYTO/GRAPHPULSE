package main

import (
	"fmt"
	"os"
)

const version = "v0.1.0-dev"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Println("graphpulse", version)
		return
	}
	fmt.Printf("usage: graphpulse version (graphpulse %s)\n", version)
}
