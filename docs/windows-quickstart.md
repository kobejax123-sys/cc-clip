# Windows Quick Start

This guide is the shortest path for using `cc-clip` on a **Windows local
machine** with remote Claude Code over SSH.

Release boundary:

- The default workflow is `cc-clip ssh`.
- The direct RemoteForward/shim workflow is not included in the latest stable
  release. Test it only from a source build of a commit that includes
  this feature, or from a later prerelease/release whose changelog explicitly mentions
  Windows direct clipboard support.

## Default: `cc-clip ssh`

```text
Alt+V in the session -> SSH upload of the clipboard image -> remote file path pasted into the session
```

`cc-clip ssh` runs `ssh` and passes everything through except `Alt+V`. It reads
the key from the terminal it runs in, not from a global hotkey, so it also
works when that terminal is itself remote-controlled. The remote app does not
need `xclip` or `wl-paste`.

## Prerequisites

You need all of these on your Windows machine:

- Windows 10/11
- PowerShell
- `ssh` and `scp` in `PATH`
- a working SSH host alias in `~/.ssh/config`, with key login (the upload
  cannot ask for a password)

Example:

```ssh-config
Host myserver
    HostName 10.0.0.1
    User your-username
```

Verify it works:

```powershell
ssh myserver
exit
```

## Step 1: Install `cc-clip.exe`

Install a Windows release binary from
[GitHub Releases](https://github.com/ShunmeiCho/cc-clip/releases), put
`cc-clip.exe` in a stable directory such as
`%USERPROFILE%\.local\bin`, and add that directory to your user `PATH`.

If your release includes `scripts/install.ps1`, use the PowerShell installer:

```powershell
irm https://raw.githubusercontent.com/ShunmeiCho/cc-clip/main/scripts/install.ps1 | iex
```

It downloads the latest Windows zip, verifies `checksums.txt`, and installs
`cc-clip.exe` to `%USERPROFILE%\.local\bin` by default. Do not use the latest
release installer to test the direct RemoteForward/shim path; that feature is
not in the latest stable release.

If you want a different install directory:

```powershell
$env:CC_CLIP_INSTALL_DIR="$HOME\bin"; irm https://raw.githubusercontent.com/ShunmeiCho/cc-clip/main/scripts/install.ps1 | iex
```

If the installer tells you to add the directory to `PATH`, add it to your
**user** PATH and open a new terminal.

Verify:

```powershell
cc-clip --version
```

## Step 2: Connect

```powershell
cc-clip ssh myserver
```

It takes the same options as `ssh`. To keep typing `ssh myserver` instead, run
this once and open a new PowerShell window:

```powershell
cc-clip ssh --install
```

It adds an `ssh` function to your PowerShell profiles. Other programs, and
`ssh.exe`, still run the original. `cc-clip ssh --uninstall` removes it.

Then:

1. Copy or screenshot an image on Windows
2. Press `Alt+V` in the remote Claude Code or Codex session

`cc-clip` uploads the image to `~/.cache/cc-clip/uploads` on `myserver` and
pastes its path. Keys typed during the upload arrive after the path. Without an
image on the clipboard, `Alt+V` goes to the remote app unchanged. If the upload
fails, the reason is pasted instead, as `[cc-clip: ...]`.

To upload without a session:

```powershell
cc-clip send myserver
```

`cc-clip send myserver --paste` also types the path into the focused window
with a synthesized `Ctrl+Shift+V`. It types nothing if the focus moves first.

## Experimental: Direct Remote Clipboard

This section is for source builds and future explicit prereleases only. It is
not part of the latest stable release.

The experimental Windows direct path tries to match the macOS/Linux model:

```text
Windows clipboard -> local cc-clip daemon <- SSH RemoteForward <- remote shim <- Claude Code
```

In this mode, the remote `xclip` / `wl-paste` shim asks the local Windows
daemon for clipboard text or image data through the SSH tunnel. This avoids
choosing a host locally, but it depends on the remote app actually calling
`xclip` or `wl-paste` in a supported shape.

For source testing before a release, build the Windows binary and a remote
Linux binary from a commit that includes this feature:

```powershell
$env:GOOS="windows"; $env:GOARCH="amd64"; go build -o .\dist\cc-clip-windows.exe .\cmd\cc-clip
$env:GOOS="linux"; $env:GOARCH="amd64"; go build -o .\dist\cc-clip-linux-amd64 .\cmd\cc-clip
Remove-Item Env:GOOS, Env:GOARCH
```

Use the source-built Windows binary for the local daemon:

```powershell
.\dist\cc-clip-windows.exe service install
```

Make sure your SSH host has a RemoteForward:

```ssh-config
Host myserver
    RemoteForward 18339 127.0.0.1:18339
    ControlMaster no
    ControlPath none
```

Deploy the source-built remote binary:

```powershell
.\dist\cc-clip-windows.exe connect myserver --claude --force --local-bin .\dist\cc-clip-linux-amd64
```

After a release containing this feature is published, the normal setup path is:

```powershell
cc-clip setup myserver --claude
```

Then close old SSH sessions and open a fresh one:

```powershell
ssh myserver
```

Inside that remote shell:

```sh
which xclip
cc-clip status
```

`which xclip` should resolve to `~/.local/bin/xclip` when the shim is first in
`PATH`.

Security note: only run direct setup against remote hosts you trust. The daemon
token lets the remote shim request the current Windows clipboard **text and
image** content while the SSH tunnel is open. Images are capped at 20MB and text
at 1MB by default (`CC_CLIP_MAX_IMAGE_MB` / `CC_CLIP_MAX_TEXT_MB`), but the
token is still the access-control boundary.

### Experimental Stability Notes

The direct path is intentionally not the Windows default yet. It needs more
real-world coverage across:

- Windows 10 and Windows 11
- Windows Terminal, WezTerm, PuTTY, OpenSSH console, and tmux
- Snipping Tool, browser copied images, Office/Teams/WeChat-style rich
  clipboard data, and delayed-render clipboard providers
- remote tools that use different `xclip` / `wl-paste` argument patterns

If the direct path does not trigger, keep using `cc-clip ssh`.

## Troubleshooting

If `Alt+V` does nothing in a `cc-clip ssh` session, check the upload on its own:

```powershell
cc-clip send myserver
```

It prints the remote path, or the reason it failed.

If experimental direct paste does not work:

1. Confirm the Windows daemon is running:

    ```powershell
    cc-clip service status
    ```

2. Confirm the SSH config contains the forward:

    ```powershell
    type $HOME\.ssh\config
    ```

3. Open a new SSH session and check the remote can reach the daemon through
   the tunnel:

    ```sh
    curl -sf http://127.0.0.1:18339/health
    ```

    A healthy tunnel answers `{"service":"cc-clip","status":"ok"}`. Do not use
    a bare TCP check such as `bash -c 'echo >/dev/tcp/127.0.0.1/18339'` — a
    stale `sshd` from an earlier session keeps the port open after its client
    is gone, so the handshake succeeds while nothing reaches the daemon. That
    is why `cc-clip connect` and `cc-clip doctor` ask the daemon to identify
    itself instead.

4. Confirm the shim is first in `PATH`:

    ```sh
    which xclip
    head -1 "$(which xclip)"
    ```

If that still fails, check the main troubleshooting guide:

- [Troubleshooting Guide](troubleshooting.md)
