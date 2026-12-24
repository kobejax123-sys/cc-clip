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
			"[Console]::OutputEncoding = [Text.Encoding]::UTF8; $PROFILE; try { Get-ExecutionPolicy -ErrorAction Stop } catch { 'Unknown' }")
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
	if install {
		printSSHSetupHints()
	}
	fmt.Println("Open a new PowerShell window for this to take effect.")
}

// printSSHSetupHints tells a first-time user what else is needed before
// "ssh <host>" will work with cc-clip. --install only edits PowerShell profiles;
// it does not check or test SSH access.
func printSSHSetupHints() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	sshDir := filepath.Join(home, ".ssh")
	if !hasSSHKey(sshDir) {
		fmt.Printf("\nwarning: no SSH key found in %s (e.g. id_ed25519 / id_rsa).\n"+
			"cc-clip uploads images without a password prompt, so key login is required.\n"+
			"Create one with:  ssh-keygen -t ed25519\n"+
			"Then add ~/.ssh/id_ed25519.pub to the remote ~/.ssh/authorized_keys.\n", sshDir)
	}
	if !hasSSHHost(sshDir) {
		fmt.Printf("\nwarning: no Host entries found in %s.\n"+
			"Add your server, for example:\n"+
			"  Host myserver\n"+
			"      HostName 10.0.0.1\n"+
			"      User your-username\n", filepath.Join(sshDir, "config"))
	}
	fmt.Println("\nNext steps:")
	fmt.Println("  1. Make sure `ssh <host>` logs in without asking for a password.")
	fmt.Println("  2. Open a new PowerShell window and run: ssh <host>")
	fmt.Println("  3. In the remote session, press Alt+V to paste a clipboard image.")
	fmt.Println("  Check the setup with: cc-clip doctor --host <host>")
}

// hasSSHKey reports whether ~/.ssh contains a private key file (id_*) or the
// config points at one via IdentityFile.
func hasSSHKey(sshDir string) bool {
	entries, err := os.ReadDir(sshDir)
	if err == nil {
		for _, e := range entries {
			name := e.Name()
			if !e.IsDir() && strings.HasPrefix(name, "id_") && !strings.HasSuffix(name, ".pub") {
				return true
			}
		}
	}
	config, err := os.ReadFile(filepath.Join(sshDir, "config"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(config), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && strings.EqualFold(fields[0], "identityfile") {
			return true
		}
	}
	return false
}

// hasSSHHost reports whether ~/.ssh/config defines any Host entry.
func hasSSHHost(sshDir string) bool {
	config, err := os.ReadFile(filepath.Join(sshDir, "config"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(config), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && strings.EqualFold(fields[0], "host") {
			return true
		}
	}
	return false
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
