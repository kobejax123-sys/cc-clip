//go:build windows

package win32

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"
)

// conptyVersion is the Microsoft.Windows.Console.ConPTY NuGet version of the
// embedded files. The ConPTY that ships with Windows swallows mouse modes and
// color queries on some builds, which breaks full-screen programs.
const conptyVersion = "1.25.261218001"

const (
	extendedStartupInfoPresent       = 0x00080000
	procThreadAttributePseudoConsole = 0x00020016
)

var (
	kernel32DLL             = syscall.NewLazyDLL("kernel32.dll")
	procInitializeAttrList  = kernel32DLL.NewProc("InitializeProcThreadAttributeList")
	procUpdateAttr          = kernel32DLL.NewProc("UpdateProcThreadAttribute")
	procDeleteAttrList      = kernel32DLL.NewProc("DeleteProcThreadAttributeList")
	procSetConsoleMode      = kernel32DLL.NewProc("SetConsoleMode")
	procGetScreenBufferInfo = kernel32DLL.NewProc("GetConsoleScreenBufferInfo")
)

// ConPTY is a process running inside a pseudo console.
type ConPTY struct {
	Input  *os.File
	Output *os.File

	mu      sync.Mutex
	closed  bool
	handle  uintptr
	resize  *syscall.Proc
	close   *syscall.Proc
	process syscall.Handle
}

type startupInfoEx struct {
	syscall.StartupInfo
	attributeList *byte
}

func packCoord(cols, rows int) uintptr {
	return uintptr(uint32(uint16(cols)) | uint32(uint16(rows))<<16)
}

func extractConPTY() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "cc-clip", "conpty-"+conptyVersion)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	for name, want := range map[string][]byte{"conpty.dll": conptyDLL, "OpenConsole.exe": openConsoleEXE} {
		path := filepath.Join(dir, name)
		if got, err := os.ReadFile(path); err == nil && bytes.Equal(got, want) {
			continue
		}
		if err := os.WriteFile(path, want, 0755); err != nil {
			return "", err
		}
	}
	return filepath.Join(dir, "conpty.dll"), nil
}

// StartConPTY runs argv in a new pseudo console of the given size.
func StartConPTY(argv []string, cols, rows int) (*ConPTY, error) {
	dllPath, err := extractConPTY()
	if err != nil {
		return nil, fmt.Errorf("cannot load bundled ConPTY: %w", err)
	}
	dll, err := syscall.LoadDLL(dllPath)
	if err != nil {
		return nil, fmt.Errorf("cannot load bundled ConPTY: %w", err)
	}
	create, err := dll.FindProc("ConptyCreatePseudoConsole")
	if err != nil {
		return nil, err
	}
	resize, err := dll.FindProc("ConptyResizePseudoConsole")
	if err != nil {
		return nil, err
	}
	closeProc, err := dll.FindProc("ConptyClosePseudoConsole")
	if err != nil {
		return nil, err
	}

	var inRead, inWrite, outRead, outWrite syscall.Handle
	if err := syscall.CreatePipe(&inRead, &inWrite, nil, 0); err != nil {
		return nil, fmt.Errorf("CreatePipe: %w", err)
	}
	defer syscall.CloseHandle(inRead)
	if err := syscall.CreatePipe(&outRead, &outWrite, nil, 0); err != nil {
		syscall.CloseHandle(inWrite)
		return nil, fmt.Errorf("CreatePipe: %w", err)
	}
	defer syscall.CloseHandle(outWrite)

	c := &ConPTY{
		Input:  os.NewFile(uintptr(inWrite), "conpty-input"),
		Output: os.NewFile(uintptr(outRead), "conpty-output"),
		resize: resize,
		close:  closeProc,
	}
	hr, _, _ := create.Call(packCoord(cols, rows), uintptr(inRead), uintptr(outWrite), 0, uintptr(unsafe.Pointer(&c.handle)))
	if int32(hr) < 0 {
		c.Input.Close()
		c.Output.Close()
		return nil, fmt.Errorf("CreatePseudoConsole failed: HRESULT 0x%08X", uint32(hr))
	}
	if err := c.start(argv); err != nil {
		// Closing the output first keeps ClosePseudoConsole from waiting for a reader.
		c.Output.Close()
		c.Close()
		c.Input.Close()
		return nil, err
	}
	return c, nil
}

func (c *ConPTY) start(argv []string) error {
	var size uintptr
	procInitializeAttrList.Call(0, 1, 0, uintptr(unsafe.Pointer(&size)))
	if size == 0 {
		return fmt.Errorf("InitializeProcThreadAttributeList returned no size")
	}
	attrs := make([]byte, size)
	if r, _, err := procInitializeAttrList.Call(uintptr(unsafe.Pointer(&attrs[0])), 1, 0, uintptr(unsafe.Pointer(&size))); r == 0 {
		return fmt.Errorf("InitializeProcThreadAttributeList: %w", err)
	}
	defer procDeleteAttrList.Call(uintptr(unsafe.Pointer(&attrs[0])))
	// The attribute value is the HPCON itself, not a pointer to it.
	if r, _, err := procUpdateAttr.Call(uintptr(unsafe.Pointer(&attrs[0])), 0, procThreadAttributePseudoConsole,
		c.handle, unsafe.Sizeof(c.handle), 0, 0); r == 0 {
		return fmt.Errorf("UpdateProcThreadAttribute: %w", err)
	}

	var si startupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	// Explicitly no std handles, so the child cannot pick up ours and bypass the pseudo console.
	si.Flags = syscall.STARTF_USESTDHANDLES
	si.StdInput, si.StdOutput, si.StdErr = syscall.InvalidHandle, syscall.InvalidHandle, syscall.InvalidHandle
	si.attributeList = &attrs[0]

	var cmdline string
	for i, a := range argv {
		if i > 0 {
			cmdline += " "
		}
		cmdline += syscall.EscapeArg(a)
	}
	cmdline16, err := syscall.UTF16PtrFromString(cmdline)
	if err != nil {
		return err
	}
	var pi syscall.ProcessInformation
	if err := syscall.CreateProcess(nil, cmdline16, nil, nil, false, extendedStartupInfoPresent, nil, nil, &si.StartupInfo, &pi); err != nil {
		return fmt.Errorf("cannot start %s: %w", argv[0], err)
	}
	syscall.CloseHandle(pi.Thread)
	c.process = pi.Process
	return nil
}

// Wait blocks until the process exits and returns its exit code.
func (c *ConPTY) Wait() (int, error) {
	if _, err := syscall.WaitForSingleObject(c.process, syscall.INFINITE); err != nil {
		return 0, err
	}
	var code uint32
	if err := syscall.GetExitCodeProcess(c.process, &code); err != nil {
		return 0, err
	}
	return int(code), nil
}

// Resize changes the size of the pseudo console.
func (c *ConPTY) Resize(cols, rows int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.resize.Call(c.handle, packCoord(cols, rows))
	}
}

// Close closes the pseudo console; Output then reads through to EOF.
func (c *ConPTY) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed {
		c.closed = true
		c.close.Call(c.handle)
	}
}

// SetConsoleMode sets the mode of a console handle.
func SetConsoleMode(h syscall.Handle, mode uint32) error {
	if r, _, err := procSetConsoleMode.Call(uintptr(h), uintptr(mode)); r == 0 {
		return fmt.Errorf("SetConsoleMode: %w", err)
	}
	return nil
}

// ConsoleSize returns the visible size of a console output handle.
func ConsoleSize(h syscall.Handle) (cols, rows int, err error) {
	var info struct {
		size, cursor             [2]int16
		attributes               uint16
		left, top, right, bottom int16
		maxSize                  [2]int16
	}
	if r, _, callErr := procGetScreenBufferInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&info))); r == 0 {
		return 0, 0, fmt.Errorf("GetConsoleScreenBufferInfo: %w", callErr)
	}
	return int(info.right-info.left) + 1, int(info.bottom-info.top) + 1, nil
}
