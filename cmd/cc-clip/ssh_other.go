//go:build !windows

package main

import "log"

func cmdSSH() {
	log.Fatal("ssh is only supported on Windows")
}
