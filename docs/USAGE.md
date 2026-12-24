# cc-clip 使用文档

> cc-clip：把本地（Windows/macOS）剪贴板桥接到远程 Linux 主机，让远程终端里的 Claude Code / Codex 也能「粘贴图片」——本质是**剪贴板图片 → 上传成远程文件路径 → 粘贴路径**。

---

## 1. 一句话原理

用 `cc-clip ssh <HOST>` 代替 `ssh <HOST>`。它把按键和输出原样转发，只拦下 `Alt+V`：把剪贴板图片上传到同一台主机，再把远程路径粘贴进当前会话。

```
Alt+V → 读取剪贴板图片 → SSH 连接池上传 → 远端 ~/.cache/cc-clip/uploads/clip-*.png → 路径粘贴进当前会话
```

按键取自它所在的终端，不依赖全局热键和前台窗口，因此经远程终端（如 airhand）操作这台电脑时同样可用。

---

## 2. 初次安装（fork 版）

> **远端无需安装**：上传走 SSH 连接池内嵌 helper，自动下发到目标主机。
> **前置条件**：已配置到目标主机的免密 SSH（`~/.ssh/config` 别名）。

### 方式一：直接下载 exe（推荐，免编译）

最新版 **v0.14.8** 的 Release 已附带可直接运行的 `cc-clip.exe`：

1. 打开 `github.com/kobejax123-sys/cc-clip/releases/tag/v0.14.8`
2. 在 Assets 区下载 `cc-clip.exe`
3. 放到 PATH 目录下（Windows 示例：`C:\Users\<你的用户名>\.local\bin\cc-clip.exe`；macOS/Linux：`~/.local/bin/cc-clip`）
4. 验证：`cc-clip version` 应输出 `cc-clip v0.14.8`

> `~/.local/bin` 需已加入 PATH；若没有，把 `export PATH="$HOME/.local/bin:$PATH"` 追加到 shell 配置（`~/.bashrc` / `~/.profile`）。

### 方式二：源码构建（需要 Go 1.25+）

```bash
git clone https://github.com/kobejax123-sys/cc-clip.git
cd cc-clip
git checkout feature/clipboard-copy-image
go build -o ~/.local/bin/cc-clip.exe ./cmd/cc-clip
cc-clip version   # 验证安装
```

> 直接 `go build` 版本号显示 `dev`；要带版本号：`go build -ldflags "-X main.version=v0.14.8"`。网络受限环境（模块拉不下来）可加 `export GOPROXY=https://goproxy.cn,direct`。官方 `scripts/install.ps1` 硬编码上游仓库，装不了 fork，请用本页两种方式之一。

从带全局热键的旧版升级时，先用**旧版** exe 停掉热键，再覆盖文件：

```bat
cc-clip hotkey --disable-autostart
```

---

## 3. 快速上手（Windows）

```bat
cc-clip ssh <HOST>
```

想继续敲 `ssh <HOST>`，执行一次下面的命令，再新开 PowerShell 窗口：

```bat
cc-clip ssh --install
```

它在 PowerShell 5.1 和 7 的配置文件里加一个 `ssh` 函数，`git`、`scp` 等程序和 `ssh.exe` 不受影响；`cc-clip ssh --uninstall` 可撤销。

`ssh` 的参数照常可用。连上之后截图或复制图片，在 Claude Code / Codex 里按 `Alt+V`。

- 上传期间输入的内容会排在图片路径之后。
- 剪贴板里没有图片时，`Alt+V` 原样发给远端程序。
- 上传失败时，输入框里会出现 `[cc-clip: 原因]`。

---

## 4. 常用命令

### 图片上传并粘贴（一次性的 `send`）

```bat
:: 把剪贴板图片上传到 <HOST> ，并用合成的 Ctrl+Shift+V 注入当前窗口
cc-clip send <HOST> --paste

:: 不注入，只输出远程路径
cc-clip send <HOST>

:: 上传指定文件而非剪贴板
cc-clip send <HOST> C:\path\to\img.png --paste
```

### 状态与体检

```bat
cc-clip version              :: 版本号（当前最新 = v0.14.8）
cc-clip status               :: 各组件状态（daemon/token/服务）
cc-clip doctor               :: 本地健康检查
cc-clip doctor --host <HOST>  :: 端到端体检（经 SSH 检查远端）
```

### 远程 → 本地反向复制（需 SSH 隧道）

```bash
# 在远端主机上：
cat file.txt | cc-clip copy   # 内容原样进入本地剪贴板（无软换行）
```

### 主机与更新

```bat
cc-clip hosts list            :: 本机连接过的远端主机
cc-clip hosts forget <HOST>    :: 停止本地跟踪（不动远端）
cc-clip update --check        :: 检查是否有新版本
```

---

## 5. 支持能力

| 项目 | 说明 |
|---|---|
| 图片格式 | **gif / jpeg / png**（`image.Decode` 嗅探，浏览器复制的 JPEG、网页 CF_HTML 均支持） |
| 复制来源 | 剪贴板图片位图（PNG/JPEG）、CF_HTML 内嵌 `data:image/...;base64`、CF_HDROP 文件/缩略图路径 |
| 上传方式 | SSH 连接池长连接（`cc-clip ssh` 会话内常驻一条 `ssh 主机 helper` 子进程，免握手） |
| 远端清理 | 上传目录内超过 **24 小时**的文件自动 `find -mmin +1440` 删除 |
| 断线自愈 | 上传失败 → 断连重拨一次 → 仍失败回退一次性 SSH；远端重启后自动透明恢复 |
| 剪贴板恢复 | 仅 `send --paste`：粘贴后后台恢复图片剪贴板（原生 Win32 写入，~150ms 后执行） |

---

## 6. 文件位置

| 项 | 路径 |
|---|---|
| 内嵌的微软 ConPTY 组件 | `%LocalAppData%\cc-clip\conpty-<版本>\`（首次运行自动释放） |
| 远端上传目录 | `~/.cache/cc-clip/uploads/`（文件名 `clip-<日期>-<随机>.png` 等） |

---

## 7. 常见问题排查

- **按 `Alt+V` 没反应**：确认是用 `cc-clip ssh` 连接的，再单独运行 `cc-clip send <HOST>`，它会输出远程路径或失败原因。
- **提示 Permission denied**：上传时无法输入密码，需要先配好密钥免密登录。
- **远端目录乱/积压**：TTL 只清 24h 以上文件，可手动 `ssh <HOST> 'rm -rf ~/.cache/cc-clip/uploads/*'`。
- **无法连接远端**：确认 `~/.ssh/config` 别名 `<HOST>` 可用、密钥免密登录正常，然后 `cc-clip doctor --host <HOST>`。

---

## 8. 版本演进速览

| 版本 | 内容 |
|---|---|
| v0.12.0 | CF_HTML / CF_HDROP 识别（复制图片判定重写为可测纯函数） |
| v0.13.0 | 远端 uploads 24h TTL 清理 + 解析器抽成纯函数可单测 |
| v0.14.0 | SSH 连接池（消除每次粘贴握手，暖态 ~210ms） |
| v0.14.1 | 异步剪贴板恢复（粘贴先返回，恢复后台执行） |
| v0.14.2 | 原生 Win32 剪贴板写入（弃用 PowerShell，~370ms/次 → 近 0） |
| v0.14.3 | 修复 JPEG 复制恢复失败（弃用硬编码 png.Decode） |
| v0.14.5 | 以上三版 squash 合并发布 |
| v0.14.6 | 修复开机自启被陈旧 stop 哨兵吞掉：自启 VBS 只在自身已轮询时响应 stop |
| v0.14.7 | 修复开机自启真正失效：VBS 重定向曾锁住 hotkey.log 致 exe 无法打开日志而退出（改独立 launch log） |
| v0.14.8 | Windows 改用 `cc-clip ssh` 内嵌 ConPTY + `Alt+V` 贴图（移除全局热键、托盘和开机自启）；新增 `cc-clip ssh --install`、exe 图标，以及 `--install` 的密钥/配置检查与提示 |
