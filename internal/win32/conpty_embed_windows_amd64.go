package win32

import _ "embed"

//go:embed conpty/amd64/conpty.dll
var conptyDLL []byte

//go:embed conpty/amd64/OpenConsole.exe
var openConsoleEXE []byte
