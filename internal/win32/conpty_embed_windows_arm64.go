package win32

import _ "embed"

//go:embed conpty/arm64/conpty.dll
var conptyDLL []byte

//go:embed conpty/arm64/OpenConsole.exe
var openConsoleEXE []byte
