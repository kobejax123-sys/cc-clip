//go:build windows

package main

import (
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/shunmei/cc-clip/internal/win32"
)

const (
	enableProcessedOutput           = 0x0001
	enableVirtualTerminalProcessing = 0x0004
	disableNewlineAutoReturn        = 0x0008
	enableVirtualTerminalInput      = 0x0200
)

// cmdSSH runs ssh in a pseudo console and passes everything through, except
// Alt+V: with an image on the clipboard, it uploads the image to the same host
// and pastes the remote path into the session.
func cmdSSH() {
	args := os.Args[2:]
	if len(args) == 1 && (args[0] == "--install" || args[0] == "--uninstall") {
		configureSSHProfiles(args[0] == "--install")
		return
	}
	host, uploadArgs, interactive := parseSSHArgs(args)
	ssh, err := exec.LookPath("ssh")
	if err != nil {
		log.Fatalf("cannot find ssh: %v", err)
	}
	argv := append([]string{ssh}, args...)

	stdin, stdout := syscall.Handle(os.Stdin.Fd()), syscall.Handle(os.Stdout.Fd())
	var inMode, outMode uint32
	if !interactive || syscall.GetConsoleMode(stdin, &inMode) != nil || syscall.GetConsoleMode(stdout, &outMode) != nil {
		os.Exit(runPlainSSH(argv))
	}

	// The upload runs while keyboard input is held back, so it must fail
	// rather than wait for a password or a dead connection.
	sshExtraArgs = append([]string{
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=10",
		"-o", "ServerAliveInterval=5",
		"-o", "ServerAliveCountMax=3",
	}, uploadArgs...)

	// Log lines would land in the middle of the remote program's screen.
	log.SetOutput(io.Discard)
	code, err := runSSHSession(argv, host, stdin, stdout, inMode, outMode)
	closePooledSSH()
	log.SetOutput(os.Stderr)
	if err != nil {
		log.Fatalf("ssh failed: %v", err)
	}
	os.Exit(code)
}

func runPlainSSH(argv []string) int {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		log.Fatalf("ssh failed: %v", err)
	}
	return cmd.ProcessState.ExitCode()
}

func runSSHSession(argv []string, host string, stdin, stdout syscall.Handle, inMode, outMode uint32) (int, error) {
	cols, rows, err := win32.ConsoleSize(stdout)
	if err != nil {
		return 0, err
	}
	if err := win32.SetConsoleMode(stdout, outMode|enableProcessedOutput|enableVirtualTerminalProcessing|disableNewlineAutoReturn); err != nil {
		return 0, err
	}
	defer win32.SetConsoleMode(stdout, outMode)
	if err := win32.SetConsoleMode(stdin, enableVirtualTerminalInput); err != nil {
		return 0, err
	}
	defer win32.SetConsoleMode(stdin, inMode)

	pty, err := win32.StartConPTY(argv, cols, rows)
	if err != nil {
		return 0, err
	}

	drained := make(chan struct{})
	go func() {
		defer close(drained)
		_, _ = io.Copy(os.Stdout, pty.Output)
	}()
	go forwardInput(stdin, pty.Input, host)
	go func() {
		for range time.Tick(100 * time.Millisecond) {
			c, r, err := win32.ConsoleSize(stdout)
			if err == nil && (c != cols || r != rows) {
				cols, rows = c, r
				pty.Resize(c, r)
			}
		}
	}()

	code, err := pty.Wait()
	pty.Close()
	<-drained
	// The pseudo console asked our console for win32 input and focus events.
	_, _ = os.Stdout.WriteString("\x1b[?9001l\x1b[?1004l")
	return code, err
}

func forwardInput(stdin syscall.Handle, pty io.Writer, host string) {
	var lastPaste time.Time
	var units []uint16
	var pending []byte
	buf := make([]uint16, 4096)
	for {
		// Not os.Stdin: it treats Ctrl+Z as end of file.
		var n uint32
		if err := syscall.ReadConsole(stdin, &buf[0], uint32(len(buf)), &n, nil); err != nil {
			return
		}
		units = append(units, buf[:n]...)
		end := len(units)
		if end > 0 && units[end-1] >= 0xd800 && units[end-1] < 0xdc00 {
			end--
		}
		data := append(pending, string(utf16.Decode(units[:end]))...)
		units = append([]uint16(nil), units[end:]...)

		tail := partialKey.FindIndex(data)
		if tail != nil {
			pending = append([]byte(nil), data[tail[0]:]...)
			data = data[:tail[0]]
		} else {
			pending = nil
		}

		for len(data) > 0 {
			start, stop, ok := findAltV(data)
			if !ok {
				start = len(data)
			}
			if start > 0 {
				if _, err := pty.Write(data[:start]); err != nil {
					return
				}
			}
			if !ok {
				break
			}
			// Key repeats queue up during the upload; one press is one image.
			if time.Since(lastPaste) > 300*time.Millisecond {
				text, pasted := pasteImage(host)
				if !pasted {
					text = string(data[start:stop])
				} else {
					lastPaste = time.Now()
				}
				if _, err := io.WriteString(pty, text); err != nil {
					return
				}
			}
			data = data[stop:]
		}
	}
}

// pasteImage uploads the clipboard image and returns what to type into the
// session. It returns false when the clipboard has no image.
func pasteImage(host string) (string, bool) {
	result, err := uploadImage(host, defaultRemoteUploadDir, "")
	if errors.Is(err, errNoClipboardImage) {
		return "", false
	}
	text := ""
	if err != nil {
		text = "[cc-clip: " + strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return ' '
			}
			return r
		}, err.Error()) + "]"
	} else {
		if result.TempFile {
			os.Remove(result.LocalImagePath)
		}
		text = result.RemotePath
	}
	return "\x1b[200~" + text + "\x1b[201~", true
}

// altVKey matches a V key press in the encodings a console may send: ESC v,
// win32-input-mode (ESC [ vk ; scan ; char ; down ; modifiers ; repeat _) and
// the kitty keyboard protocol (ESC [ char ; modifiers u).
var altVKey = regexp.MustCompile(`\x1bv|\x1b\[86;\d*;\d*;1;(\d+);\d*_|\x1b\[118(?::\d*)*;(\d+)(?::1)?(?:;[\d:]*)?u`)

// partialKey matches the start of one of those sequences cut off by the end of a read.
var partialKey = regexp.MustCompile(`\x1b\[(?:86|118)[\d;:]*$`)

func findAltV(data []byte) (start, stop int, ok bool) {
	for _, m := range altVKey.FindAllSubmatchIndex(data, -1) {
		switch {
		case m[2] >= 0:
			mods, _ := strconv.Atoi(string(data[m[2]:m[3]]))
			// 0x03: either Alt. 0x1c: either Ctrl, Shift.
			ok = mods&0x03 != 0 && mods&0x1c == 0
		case m[4] >= 0:
			mods, _ := strconv.Atoi(string(data[m[4]:m[5]]))
			// The value is the modifiers plus one. 2: Alt. 0xc0: Caps Lock, Num Lock.
			ok = (mods-1)&^0xc0 == 2
		default:
			ok = true
		}
		if ok {
			return m[0], m[1], true
		}
	}
	return 0, 0, false
}

// parseSSHArgs finds the destination in ssh's arguments, and the options the
// upload needs to reach the same host. interactive reports whether ssh will
// open a terminal session there, rather than run a command or only print something.
func parseSSHArgs(args []string) (host string, uploadArgs []string, interactive bool) {
	const withValue = "BDEFIJLOPQRSWbceilmopw"
	const forUpload = "FJilop"
	const noSession = "GNOQTVWfs"
	forceTTY, session, command := false, true, false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			rest := args[i+1:]
			if host == "" && len(rest) > 0 {
				host, rest = rest[0], rest[1:]
			}
			command = len(rest) > 0
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			// ssh also accepts options after the host; the next plain word is the remote command.
			if host != "" {
				command = true
				break
			}
			host = arg
			continue
		}
		for j := 1; j < len(arg); j++ {
			if arg[j] == 't' {
				forceTTY = true
			}
			if strings.ContainsRune(noSession, rune(arg[j])) {
				session = false
			}
			if !strings.ContainsRune(withValue, rune(arg[j])) {
				continue
			}
			value := arg[j+1:]
			if value == "" {
				i++
				if i == len(args) {
					return "", nil, false
				}
				value = args[i]
			}
			if strings.ContainsRune(forUpload, rune(arg[j])) {
				uploadArgs = append(uploadArgs, "-"+string(arg[j]), value)
			}
			break
		}
	}
	return host, uploadArgs, host != "" && session && (!command || forceTTY)
}
