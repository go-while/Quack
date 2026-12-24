# Install Quack

[orz and mise](../README.md#downloads) · [Linux](#linux) · [macOS](#macos) · [Windows](#windows) · [FreeBSD](#freebsd) · [NetBSD](#netbsd) · [OpenBSD](#openbsd)

The downloads below point to the [latest release](https://github.com/QuackEditor/Quack/releases/latest).
You can [check the download](https://github.com/QuackEditor/Quack/releases/latest/download/SHA256SUMS) or [build from source](guide.md#build-and-run).

**Upgrading from an earlier version?** Since [0.12.1](https://github.com/QuackEditor/Quack/releases/tag/v0.12.1), Quack asks for [project trust](guide.md#language-servers) before starting language servers. If you already use them, click the language name in the status bar and choose **Trust** once for each folder you trust.

Quack needs OpenGL 3.3 and a [system monospace font](guide.md#scaling-and-fonts). Install Git for change markers, diffs, history and remote sync.

On Linux and BSD, **Open folder** uses the system picker through the XDG desktop portal and falls back to Zenity or KDialog. For **Open remote**, set up [OpenSSH key access](guide.md#remote-folders-over-ssh) on your machine. The remote Unix host needs Python 3.8 or newer.

## macOS

**Download** · [Intel](https://github.com/QuackEditor/Quack/releases/latest/download/quack-darwin-amd64.zip) · [Apple Silicon](https://github.com/QuackEditor/Quack/releases/latest/download/quack-darwin-arm64.zip)

Unzip the download, drag **Quack.app** to **Applications** and open it once. Look for the yellow duck on a graphite background in Finder and the Dock.

The app includes its libraries and ripgrep. Both Mac builds are ad-hoc signed but not yet notarized by Apple, so macOS may block the first launch. If it can’t verify the developer and you trust the download, go to **System Settings → Privacy & Security**, click **Open Anyway** and confirm. [Apple’s guide to opening downloaded apps](https://support.apple.com/en-us/102445) explains the different warnings.

You can also remove the quarantine flag in Terminal. Use this only for downloads from [official Quack releases](https://github.com/QuackEditor/Quack/releases).

```sh
xattr -dr com.apple.quarantine /Applications/Quack.app
```

To use `quack` from any folder in Terminal, add this line to `~/.zshrc` (or `~/.bash_profile` for Bash).

```sh
alias quack='/Applications/Quack.app/Contents/MacOS/quack'
```

Open a new terminal tab and run `quack -version`, then `quack .` in your project.

## Windows

**Download** · [Intel / AMD](https://github.com/QuackEditor/Quack/releases/latest/download/quack-windows-amd64.zip) · [ARM64](https://github.com/QuackEditor/Quack/releases/latest/download/quack-windows-arm64.zip)

1. Choose **Extract All**. Move the extracted `quack` folder somewhere permanent, such as `%LOCALAPPDATA%\Quack`. Keep `quack.exe`, `quack-lsp.exe`, `rg.exe` and the DLLs together.
2. Search Start for **Edit environment variables for your account**. Under **User variables**, select **Path → Edit → New** and paste the full path of the folder containing `quack.exe`. Confirm with **OK**.
3. Open a new PowerShell or Command Prompt window. Run `where.exe quack` to check the path, then `quack .` from any project.

Quack doesn’t yet have a trusted Windows code-signing certificate. If SmartScreen says “Windows protected your PC” and your download is from the [official releases](https://github.com/QuackEditor/Quack/releases), click **More info**, then **Run anyway** if it’s offered. If Windows reports malware instead, don’t run the app. The ARM64 package must pass [native keyboard, mouse and screen capture tests](gui-testing.md#test-environments) before release.

## Linux

**Download** · [Intel / AMD](https://github.com/QuackEditor/Quack/releases/latest/download/quack-linux-amd64.tar.gz) · [ARM64](https://github.com/QuackEditor/Quack/releases/latest/download/quack-linux-arm64.tar.gz)

On Ubuntu 26.04 or newer, add `libsdl3-0` to the command below to use system SDL3. On Ubuntu 24.04, run it as written and use the shared library in the [downloaded archive](#unix-install).

```sh
sudo apt install libgl1 libegl1 libx11-6 libxext6 libxi6 libxrandr2 libxcursor1 libxfixes3 \
  libwayland-client0 libwayland-cursor0 libwayland-egl1 libxkbcommon0 ripgrep xdg-utils \
  libharfbuzz0b libfreetype6 fonts-noto-color-emoji fonts-firacode fonts-dejavu-core fontconfig libglib2.0-bin zenity
```

## FreeBSD

**Download** · [Intel / AMD](https://github.com/QuackEditor/Quack/releases/latest/download/quack-freebsd-amd64.tar.gz)

On FreeBSD 15.2 amd64, run this as root, then [install the archive](#unix-install) as your regular user in an X session.

```sh
pkg install sdl3 harfbuzz freetype2 mesa-libs mesa-dri libglvnd ripgrep dejavu fontconfig glib xdg-utils
```

## NetBSD

**Download** · [Intel / AMD](https://github.com/QuackEditor/Quack/releases/latest/download/quack-netbsd-amd64.tar.gz) · [ARM64](https://github.com/QuackEditor/Quack/releases/latest/download/quack-netbsd-arm64.tar.gz)

NetBSD releases include an SDL3 build with OpenGL support. On NetBSD 11.1, install the [X11 sets](guide.md#netbsd-and-openbsd) and configure the pkgsrc binary repository for your CPU. Run this as root, then [install the archive](#unix-install) as your regular user.

```sh
pkg_add harfbuzz ripgrep dejavu-ttf xdg-utils glib2
```

Make sure `/usr/pkg/bin` and `/usr/X11R7/bin` are on your `PATH` for ripgrep, desktop helpers and fonts.

## OpenBSD

**Download** · [Intel / AMD](https://github.com/QuackEditor/Quack/releases/latest/download/quack-openbsd-amd64.tar.gz) · [ARM64](https://github.com/QuackEditor/Quack/releases/latest/download/quack-openbsd-arm64.tar.gz)

On OpenBSD 8.0, include the X11 sets during installation. Run this as root, then [install the archive](#unix-install) as your regular user.

```sh
pkg_add sdl3 harfbuzz ripgrep xdg-utils glib2
```

On NetBSD and OpenBSD, folder renames are non-atomic. If a move stops partway through, follow the [recovery instructions](guide.md#renames-and-recovery).

## mise on BSD

If you already have mise, install the system packages listed above, then run the command for your BSD. The [`matching` option](https://mise.jdx.dev/dev-tools/backends/github.html#matching) keeps mise from choosing another BSD’s archive.

- **FreeBSD (amd64)** — `mise use -g 'github:QuackEditor/Quack[matching=freebsd]'`
- **NetBSD** — `mise use -g 'github:QuackEditor/Quack[matching=netbsd]'`
- **OpenBSD** — `mise use -g 'github:QuackEditor/Quack[matching=openbsd]'`

Run `quack .` in your project folder.

<a name="unix-install"></a>

## Install `quack` on Linux and BSD

In your downloads folder, replace the example filename with the archive you downloaded.

```sh
tar -xzf quack-linux-amd64.tar.gz
mkdir -p "$HOME/.local/bin"
install -m 755 quack/quack quack/quack-lsp "$HOME/.local/bin/"
```

You can omit `quack/quack-lsp` if you don’t use [language servers](guide.md#language-servers).

**On NetBSD**, install the bundled SDL3 library for OpenGL support. **On Linux**, do this only if you don’t have system SDL3. Skip this step for older archives without a `quack-libs` folder.

```sh
mkdir -p "$HOME/.local/bin/quack-libs"
install -m 644 quack/quack-libs/libSDL3.so.0 "$HOME/.local/bin/quack-libs/"
```

To run `quack` from any folder, add this line to `~/.profile` for sh or ksh, `~/.bashrc` for Bash, or `~/.zshrc` for Zsh.

```sh
export PATH="$HOME/.local/bin:$PATH"
```

Run the same `export` command in your current shell. Check `quack -version`, then open a project with `quack .` or a file with `quack path/to/file`.

On Linux and BSD, run `quack -install-desktop` to add Quack and its duck icon to your applications menu. Run it again if you move the executable.
