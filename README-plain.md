<p align="center">
  <a href="https://quackeditor.github.io/Quack/"><img src="assets/icons/quack/in-app/wordmark.svg" width="296" alt="Quack"></a><br>
  A small, fast code editor for Linux, macOS, Windows and BSD.<br>
  <a href="https://quackeditor.github.io/Quack/">Website</a>&nbsp;·&nbsp;<a href="#downloads">Downloads</a>&nbsp;·&nbsp;<a href="docs/guide.md#editing">Guide</a>
</p>

https://github.com/user-attachments/assets/598b0748-849c-42f3-90b4-2097f669cb30

<p align="center">
  <em>Night Swim</em>, 72 seconds
  (<a href="https://github.com/QuackEditor/Quack/releases/download/v0.10.0/quack-night-swim.mp4">1080p MP4</a>)
</p>

Quack is a desktop editor written in Go. It has [multiple cursors](docs/guide.md#editing), [language server](docs/guide.md#language-servers) support and a project search that includes your unsaved edits. If you use [Vim or Emacs keys](docs/guide.md#keyboard-mode), they also work in the search boxes.

The built-in [Git GUI](docs/guide.md#browse-git-history) shows the commit graph, compares branches, stages single lines and helps you resolve conflicts.

You can open folders [over SSH](docs/guide.md#remote-folders-over-ssh). Unsaved drafts stay on your own machine, and [tabs and drafts](docs/guide.md#drafts-and-recovery) are still there when you reopen a project.

<a name="downloads"></a>

## Install

<a name="install-with-orz"></a>With [orz](https://superarch.org/orz) on Linux, macOS or BSD, no root needed:

```sh
orz install quack
```

<a name="install-with-mise"></a>With [mise](https://mise.jdx.dev/getting-started.html) on Linux, macOS or Windows (BSD needs a [different command](docs/install.md#mise-on-bsd)):

```sh
mise use -g github:QuackEditor/Quack
```

mise [waits 24 hours](https://mise.jdx.dev/configuration/settings.html#minimum_release_age) before it picks up a new release, unless you change that.

Or download the [latest release](https://github.com/QuackEditor/Quack/releases/latest) for <a name="linux" href="docs/install.md#linux">Linux</a>, [macOS](#macos), [Windows](#windows), <a name="freebsd" href="docs/install.md#freebsd">FreeBSD</a>, <a name="netbsd" href="docs/install.md#netbsd">NetBSD</a> or <a name="openbsd" href="docs/install.md#openbsd">OpenBSD</a>. On Linux and BSD, unpack the archive and run `./quack` in the extracted folder.

Linux and BSD need a few [system packages](docs/install.md), however you install Quack.

If you used orz or mise, run `quack .` in a project folder. After a direct download, start Quack and choose **Open folder**, or [set up the `quack` command](docs/install.md) first.

### macOS

Quack isn't notarized by Apple yet, so macOS may block the first launch.

1. Unzip the [Mac download](docs/install.md#macos), move **Quack.app** to **Applications** and try to open it.
2. If macOS can't verify the developer, go to **System Settings → Privacy & Security** and click **Open Anyway** and confirm.

You can also remove the quarantine flag in a terminal. Only do this for a download from the [official releases](https://github.com/QuackEditor/Quack/releases).

```sh
xattr -dr com.apple.quarantine /Applications/Quack.app
```

### Windows

Choose **Extract All** on the [Windows ZIP](docs/install.md#windows), keep the files together and run **quack.exe**.

Quack has no trusted code-signing certificate yet, so SmartScreen may say "Windows protected your PC". If your download is from the [official releases](https://github.com/QuackEditor/Quack/releases), click **More info**, then **Run anyway** if it is offered. If Windows reports malware instead, don't run it.

<a name="performance"></a>

## Performance

A development build applied 262,144 edits at once and saved the file in 120 ms, on a Linux RAM disk. The chart compares Quack with Sublime Text and VSCodium, and [the test setup](docs/performance.md) is written up in the docs.

[![Edit and save times for Quack, Sublime Text and VSCodium on a Linux RAM disk and SSD](docs/quack-benchmark.png)](docs/quack-benchmark.png)

## Building and contributing

On Linux, [install the dependencies](docs/guide.md#build-and-run), then:

```sh
make
./quack .
```

Most of the code and tests are in [cmd/quack](cmd/quack). [ARCHITECTURE.md](ARCHITECTURE.md) lists which files belong to which feature.

[Bug reports](https://github.com/QuackEditor/Quack/issues/new) should include your OS, the Quack version, the steps to reproduce it, and what you expected to happen. For a [pull request](https://github.com/QuackEditor/Quack/compare), please add a regression test, run `make test` and say how you tested the change.

<a name="support"></a>

## Support

<a href="https://www.buymeacoffee.com/stagas"><img src="https://cdn.buymeacoffee.com/buttons/v2/default-yellow.png" alt="Buy me a coffee" width="181" height="50"></a>

## License

[MIT](LICENSE) © stagas
