<p align="center">
  <a href="https://quackeditor.github.io/Quack/"><img src="assets/icons/quack/in-app/wordmark.svg" width="296" alt="Quack"></a><br>
  <strong>A tiny, lightning-fast code editor.</strong><br>
  Free and open source for Linux, macOS, Windows and BSD.<br>
  ⚡ <a name="install-with-orz"></a><code>orz install quack</code>&ensp;or&ensp;
  <a name="install-with-mise"></a><code>mise use -g github:QuackEditor/Quack</code> (<a href="docs/install.md#mise-on-bsd">mise on BSD</a>)<br>
  <a href="https://quackeditor.github.io/Quack/">Website</a>&nbsp;·&nbsp;<a href="#downloads">Downloads</a>&nbsp;·&nbsp;<a href="docs/guide.md#editing">Guide</a>
</p>

https://github.com/user-attachments/assets/598b0748-849c-42f3-90b4-2097f669cb30

<p align="center">
  🎬 <em>Night Swim</em> · 72 seconds ·
  <a href="https://github.com/QuackEditor/Quack/releases/download/v0.10.0/quack-night-swim.mp4">1080p MP4</a>
</p>

## 🦆 What can the duck do?

- ⌨️ **It speaks Vim and Emacs.** [Your keys](docs/guide.md#keyboard-mode) work everywhere, even in search boxes.
- ✍️ **It types in many places at once.** Change every match in a file with [multiple cursors](docs/guide.md#editing).
- 🔎 **It finds things you haven’t saved yet.** Project search includes your open edits.
- 💡 **It knows its way around code.** Jump to definitions and rename symbols with [language servers](docs/guide.md#language-servers).
- 🌿 **It climbs Git trees.** Compare branches, stage a single line and sort out conflicts in the [Git GUI](docs/guide.md#browse-git-history).
- 🌐 **It swims to your server.** Open a folder [over SSH](docs/guide.md#remote-folders-over-ssh). Your drafts stay at home.
- 📝 **It keeps your nest warm.** Close the window whenever you like. Your [tabs and drafts](docs/guide.md#drafts-and-recovery) are there when you come back.

<a name="downloads"></a>

## 📥 Bring the duck home

**With a package manager:** run one of these, then `quack .` in your project folder. 🦆

[orz](https://superarch.org/orz) on Linux, macOS or BSD, no root needed:

```sh
orz install quack
```

[mise](https://mise.jdx.dev/getting-started.html) on Linux, macOS or Windows (BSD has [its own command](docs/install.md#mise-on-bsd)). By default, mise [waits 24 hours](https://mise.jdx.dev/configuration/settings.html#minimum_release_age) before it picks up a new release.

```sh
mise use -g github:QuackEditor/Quack
```

**Or download it:**

| System | Download | First launch |
| --- | --- | --- |
| 🍎 macOS | [Apple Silicon](https://github.com/QuackEditor/Quack/releases/latest/download/quack-darwin-arm64.zip) · [Intel](https://github.com/QuackEditor/Quack/releases/latest/download/quack-darwin-amd64.zip) | [See below](#macos) |
| 🪟 Windows | [Intel / AMD](https://github.com/QuackEditor/Quack/releases/latest/download/quack-windows-amd64.zip) · [ARM64](https://github.com/QuackEditor/Quack/releases/latest/download/quack-windows-arm64.zip) | [See below](#windows) |
| 🐧 Linux | [Intel / AMD](https://github.com/QuackEditor/Quack/releases/latest/download/quack-linux-amd64.tar.gz) · [ARM64](https://github.com/QuackEditor/Quack/releases/latest/download/quack-linux-arm64.tar.gz) | Install the <a name="linux" href="docs/install.md#linux">packages</a>, unpack, run `./quack` in the `quack` folder |
| 😈 FreeBSD | [Intel / AMD](https://github.com/QuackEditor/Quack/releases/latest/download/quack-freebsd-amd64.tar.gz) | Install the <a name="freebsd" href="docs/install.md#freebsd">packages</a>, unpack, run `./quack` in the `quack` folder |
| 🚩 NetBSD | [Intel / AMD](https://github.com/QuackEditor/Quack/releases/latest/download/quack-netbsd-amd64.tar.gz) · [ARM64](https://github.com/QuackEditor/Quack/releases/latest/download/quack-netbsd-arm64.tar.gz) | Install the <a name="netbsd" href="docs/install.md#netbsd">packages</a>, unpack, run `./quack` in the `quack` folder |
| 🐡 OpenBSD | [Intel / AMD](https://github.com/QuackEditor/Quack/releases/latest/download/quack-openbsd-amd64.tar.gz) · [ARM64](https://github.com/QuackEditor/Quack/releases/latest/download/quack-openbsd-arm64.tar.gz) | Install the <a name="openbsd" href="docs/install.md#openbsd">packages</a>, unpack, run `./quack` in the `quack` folder |

Then choose **Open folder**. The [install page](docs/install.md) shows how to get the `quack` command in your terminal. Linux and BSD need the packages with orz and mise too.

### macOS

Apple hasn’t met our duck yet (Quack isn’t notarized), so macOS may stop it at the door the first time.

1. Unzip the [Mac download](docs/install.md#macos), move **Quack.app** to **Applications** and try to open it.
2. If macOS can’t verify the developer, go to **System Settings → Privacy & Security**, click **Open Anyway** and confirm.

Prefer the terminal? This removes the quarantine flag. Only use it for downloads from the [official releases](https://github.com/QuackEditor/Quack/releases).

```sh
xattr -dr com.apple.quarantine /Applications/Quack.app
```

### Windows

Choose **Extract All** on the [Windows ZIP](docs/install.md#windows), keep the files together and run **quack.exe**.

Windows doesn’t know our duck yet either (no trusted code-signing certificate), so SmartScreen may say “Windows protected your PC”. If your download is from the [official releases](https://github.com/QuackEditor/Quack/releases), click **More info**, then **Run anyway** if it’s offered. If Windows reports malware instead, don’t run it.

<a name="performance"></a>

## ⚡ Fast little feet

We gave a development build **262,144 edits at once**, on a Linux RAM disk. It made them all and saved the file in **120 ms**. [How we tested](docs/performance.md)

[![Edit and save times for Quack, Sublime Text and VSCodium on a Linux RAM disk and SSD](docs/quack-benchmark.png)](docs/quack-benchmark.png)

## 🛠️ Build it, fix it, feed it

Quack is written in Go. To build it on Linux, [install the dependencies](docs/guide.md#build-and-run) and run these commands from the repository root.

```sh
make
./quack .
```

Most editor code and tests live in [cmd/quack](cmd/quack). The [code map](ARCHITECTURE.md) points you to the files for each feature.

- **Found a bug?** [Open an issue](https://github.com/QuackEditor/Quack/issues/new) with your OS, Quack version, steps to reproduce and the expected and actual results.
- **Have a fix?** Work on a branch in your fork, add a regression test and run `make test`. [Open a pull request](https://github.com/QuackEditor/Quack/compare) explaining the fix and how you tested it.

<a name="support"></a>

## 🍞 Bread for the duck

<a href="https://www.buymeacoffee.com/stagas"><img src="https://cdn.buymeacoffee.com/buttons/v2/default-yellow.png" alt="Buy me a coffee" width="181" height="50"></a>

## 📄 License

[MIT](LICENSE) © stagas
