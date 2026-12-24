//go:build windows

package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
)

// cmdHotkey removes what the former global hotkey left behind. Its autostart
// script restarts `cc-clip hotkey --run-loop` every 5 seconds until it finds
// the stop file, so this must keep working for every old argument.
func cmdHotkey() {
	const key = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
	const value = "cc-clip-hotkey"

	cacheDir, err := os.UserCacheDir()
	if err != nil {
		log.Fatalf("cannot find the cache directory: %v", err)
	}
	dir := filepath.Join(cacheDir, "cc-clip")
	if err := os.MkdirAll(dir, 0755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hotkey.stop"), nil, 0644); err != nil {
		log.Fatalf("cannot stop the hotkey autostart script: %v", err)
	}
	os.Remove(filepath.Join(dir, "start-hotkey.vbs"))
	os.Remove(filepath.Join(dir, "hotkey.pid"))
	query := exec.Command("reg.exe", "query", key, "/v", value)
	hideConsoleWindow(query)
	if query.Run() == nil {
		del := exec.Command("reg.exe", "delete", key, "/v", value, "/f")
		hideConsoleWindow(del)
		if out, err := del.CombinedOutput(); err != nil {
			log.Fatalf("cannot remove hotkey auto-start: %s: %v", out, err)
		}
	}
	fmt.Println("The global hotkey was replaced by `cc-clip ssh <host>`: press Alt+V in that session to paste an image.")
	fmt.Println("hotkey: auto-start removed")
}
