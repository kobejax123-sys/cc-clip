//go:build windows

package main

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const sshProfileBlock = "# >>> cc-clip ssh >>>\r\n" +
	"function ssh {\r\n" +
	"  if ($MyInvocation.ExpectingInput) { $input | ssh.exe @args }\r\n" +
	"  else { cc-clip ssh @args }\r\n" +
	"}\r\n" +
	"# <<< cc-clip ssh <<<\r\n"

var sshProfileBlockRE = regexp.MustCompile(`(?s)# >>> cc-clip ssh >>>.*?# <<< cc-clip ssh <<<\r?\n?`)

// configureSSHProfiles adds or removes the ssh function in the profiles of
// Windows PowerShell and PowerShell 7, which are separate files.
func configureSSHProfiles(install bool) {
	if install {
		if _, err := exec.LookPath("cc-clip"); err != nil {
			log.Fatalf("cc-clip must be in PATH first: %v", err)
		}
	}
	found := false
	for _, shell := range []string{"powershell", "pwsh"} {
		if _, err := exec.LookPath(shell); err != nil {
			continue
		}
		found = true
		cmd := exec.Command(shell, "-NoProfile", "-Command",
			"[Console]::OutputEncoding = [Text.Encoding]::UTF8; $PROFILE; Get-ExecutionPolicy")
		out, err := cmd.Output()
		if err != nil {
			log.Fatalf("cannot find the %s profile: %v", shell, err)
		}
		lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(string(out), "\ufeff")), "\n")
		if len(lines) != 2 {
			log.Fatalf("cannot find the %s profile: unexpected output %q", shell, out)
		}
		profile, policy := strings.TrimSpace(lines[0]), strings.TrimSpace(lines[1])
		if err := editSSHProfile(profile, install); err != nil {
			log.Fatalf("cannot update %s: %v", profile, err)
		}
		fmt.Printf("updated %s\n", profile)
		if install && (policy == "Restricted" || policy == "AllSigned") {
			fmt.Printf("%s does not run profiles (execution policy %s). Allow it with:\n"+
				"  %s -Command \"Set-ExecutionPolicy -Scope CurrentUser RemoteSigned\"\n", shell, policy, shell)
		}
	}
	if !found {
		log.Fatal("PowerShell not found")
	}
	fmt.Println("Open a new PowerShell window for this to take effect.")
}

func editSSHProfile(path string, install bool) error {
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if bytes.HasPrefix(old, []byte("\xff\xfe")) || bytes.HasPrefix(old, []byte("\xfe\xff")) {
		return errors.New("the file is UTF-16; save it as UTF-8 first")
	}
	updated := sshProfileBlockRE.ReplaceAll(old, nil)
	if install {
		if len(updated) > 0 && !bytes.HasSuffix(updated, []byte("\n")) {
			updated = append(updated, "\r\n"...)
		}
		updated = append(updated, sshProfileBlock...)
	}
	if bytes.Equal(old, updated) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, updated, 0644)
}
