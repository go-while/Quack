"""Build the native archives used by desktop tests and GitHub releases."""
import hashlib
import io
import os
import plistlib
import re
import shutil
import subprocess as sp
import sys
import tarfile
import tempfile
import urllib.request
import zipfile
from pathlib import Path

from mac_sign import package_app

RG = {
    "aarch64-pc-windows-msvc": "3302ede09745d33ca2b287bf3c6434c54cb35c3b408a7d3a265939961add5a1a",
    "x86_64-pc-windows-msvc": "f418ae83e63046a94a7b5f3a44bf3a169f66e689164856ecee02547131c73931",
    "aarch64-apple-darwin": "5a145656d5067144001bfce6648767fd3254599aa736f1ffdb7fb907760b8ca1",
    "x86_64-apple-darwin": "aa9183b0e0bfac03c5818895ad18b75001c402d230063898abfe5a58cd413caa",
}

NFPM = "github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.2"


def ripgrep(dest, arch):
    windows = sys.platform == "win32"
    target = ("aarch64" if arch == "arm64" else "x86_64") + ("-pc-windows-msvc" if windows else "-apple-darwin")
    name = "ripgrep-16.0.0-" + target + (".zip" if windows else ".tar.gz")
    with urllib.request.urlopen("https://github.com/BurntSushi/ripgrep/releases/download/16.0.0/" + name, timeout=60) as response:
        data = response.read()
    if hashlib.sha256(data).hexdigest() != RG[target]:
        raise ValueError(f"ripgrep checksum mismatch: {name}")
    stream = io.BytesIO(data)
    if windows:
        with zipfile.ZipFile(stream) as archive:
            archive.extractall(dest)
    else:
        with tarfile.open(fileobj=stream) as archive:
            archive.extractall(dest, filter="data")
    files = next(dest.glob("ripgrep-*"))
    exe = "rg.exe" if windows else "rg"
    shutil.move(files / exe, dest / exe)
    licenses = dest.parent / "Resources" if not windows else dest
    for doc in files.glob("LICENSE*"):
        shutil.copy(doc, licenses / ("ripgrep-" + doc.name))
    shutil.rmtree(files)


def windows_icon(work, arch):
    machine = {"amd64": "X64", "arm64": "ARM64"}[arch]
    shutil.copyfile("assets/icons/quack/windows/quack.ico", work / "quack.ico")
    (work / "quack.rc").write_text('1 ICON "quack.ico"\n', encoding="ascii")
    sp.check_call(["llvm-rc", "/no-preprocess", "/FO", "quack.res", "quack.rc"], cwd=work)
    sp.check_call(["llvm-cvtres", "/machine:" + machine, "/timestamp:0",
                   "/out:quack-icon.o", "quack.res"], cwd=work)
    return work / "quack-icon.o"


def windows_dlls(exe, prefix, dest):
    # Walk the imports recursively. System DLLs come from Windows.
    files = {f.name.lower(): f for f in (prefix/"bin").glob("*.dll")}
    pending = [exe]
    seen = set()
    while pending:
        path = pending.pop()
        output = sp.check_output(["llvm-objdump", "-p", path], text=True)
        for key in re.findall(r"DLL Name: (\S+)", output.lower(), re.I):
            if key not in files or key in seen or key == "opengl32.dll":
                continue
            seen.add(key)
            pending.append(Path(shutil.copy(files[key], dest)))
    print("Bundled DLLs", sorted(seen))
    for directory in (prefix/"share/licenses").iterdir():
        if directory.is_dir() and (directory.name.lower() in {
            "sdl3", "bzip2", "glib2", "gettext", "gettext-runtime",
        } or any(directory.name.lower() in name for name in seen)):
            shutil.copytree(directory, dest/"licenses"/directory.name, dirs_exist_ok=True)


def mac_icon(resources):
    # Stage an Icon Composer document with the transparent Quack master.
    # Xcode 26 generates both the layered icon and a flattened legacy icon.
    with tempfile.TemporaryDirectory() as tmp:
        work = Path(tmp).resolve()
        icon = work / "quack.icon"
        (icon / "Assets").mkdir(parents=True)
        shutil.copyfile(Path(__file__).with_name("mac-icon.json"), icon / "icon.json")
        shutil.copyfile("assets/icons/quack/linux/quack.png", icon / "Assets/quack.png")
        sp.check_call(["xcrun", "actool", icon, "--compile", resources.resolve(),
                       "--platform", "macosx", "--target-device", "mac", "--app-icon", "quack",
                       "--minimum-deployment-target", "12.0", "--optimization", "space",
                       "--output-partial-info-plist", work / "icon.plist"], stdin=sp.DEVNULL)
        shutil.copyfile("assets/icons/quack/macos/quack.icns", resources / "quack.icns")
        for name in ("Assets.car", "quack.icns"):
            if not (resources / name).stat().st_size:
                raise ValueError(f"Empty macOS icon resource: {name}")


def mac_app(root, version):
    lib = Path(".mac-deps")
    contents = root / "Contents"
    resources = contents / "Resources"
    frameworks = contents / "Frameworks"
    resources.mkdir(parents=True)
    frameworks.mkdir()
    mac_icon(resources)
    plist = dict(CFBundleExecutable="quack", CFBundleName="Quack", CFBundlePackageType="APPL",
                 CFBundleIdentifier="com.quackeditor.quack", CFBundleVersion="1",
                 CFBundleIconFile="quack", CFBundleIconName="quack",
                 CFBundleURLTypes=[dict(CFBundleURLName="com.quackeditor.extensions",
                                        CFBundleURLSchemes=["quack"])],
                 NSHighResolutionCapable=True)
    if version:
        plist.update(CFBundleVersion=version, CFBundleShortVersionString=version)
    (contents/"Info.plist").write_bytes(plistlib.dumps(plist))
    shutil.copytree(lib/"licenses", resources/"licenses")
    for f in (lib / "lib").glob("*.dylib"):
        if not f.is_symlink():
            shutil.copy(f, frameworks)
    # Resolve each versioned install name to the real file without leaving
    # symlinks or references to a runner's build directory in the zip.
    for path in [*frameworks.glob("*"), contents/"MacOS/quack-lsp", contents/"MacOS/quack-ext", contents/"MacOS/quack"]:
        path.chmod(0o755)
        for line in sp.check_output(["otool", "-L", path], text=True).splitlines()[1:]:
            if "compatibility version" not in line:
                continue
            name = line.strip().split(" (")[0]
            if name.startswith(("/System/", "/usr/lib/")):
                continue
            filename = Path(name).name
            actual = (lib/"lib"/filename).resolve(strict=True).name
            new = "@executable_path/../Frameworks/" + actual
            if actual != path.name and name != new:
                sp.check_call(["install_name_tool", "-change", name, new, path])
    return resources


def linux_packages(name, arch, version):
    env = dict(os.environ, PACKAGE_ARCH=arch, PACKAGE_VERSION=version or "0.0.0")
    # This runs on the build machine, so ignore the flags for Quack itself.
    env["CGO_ENABLED"] = "0"
    for kind in ("deb", "rpm"):
        sp.check_call(["go", "run", NFPM, "package", "--config", "packaging/nfpm.yaml",
                       "--packager", kind, "--target", f"{name}.{kind}"], env=env)


def check_extensions(tool):
    # Compile and run an extension with the packaged tool. This finds a target
    # where its JavaScript engine doesn't work.
    with tempfile.TemporaryDirectory() as tmp:
        folder = Path(tmp) / "hello"
        for command in ("new", "test"):
            sp.check_call([tool.resolve(), command, folder])


def build(target, dest):
    system, arch = target.split("-")
    actual = sp.check_output(["go", "env", "GOOS", "GOARCH"], text=True).split()
    if actual != [system, arch]:
        raise ValueError(f"expected {target}, got {actual}")
    env = os.environ.copy()
    bundle_sdl = system in ("linux", "netbsd")
    tags = ["-tags=sdl3pkgconfig"] if system == "linux" else []
    if system == "darwin":
        env["DYLD_LIBRARY_PATH"] = str(Path(".mac-deps/lib").resolve())
    elif bundle_sdl:
        # Test executables run in Go's temporary build directory. The
        # packaged editor instead finds SDL relative to its own location.
        lib = Path(".sdl3/lib").resolve()
        if system == "linux":
            env["PKG_CONFIG_PATH"] = str(lib / "pkgconfig")
        # Go caches pkg-config output across checkouts. Include this prefix
        # in the cache key without embedding it in the runtime search path.
        env["CGO_LDFLAGS"] = f'{env.get("CGO_LDFLAGS", "")} "-L{lib}"'
        env["LD_LIBRARY_PATH"] = str(lib)
    # Keep gesture and recovery checks on every target, even on runners
    # where the desktop blocks native mouse events.
    cases = ("NativeFileOperations|DesktopIcons|DesktopExec|Logo.*|MacTitleBar|MacSidebar|"
             "AutomaticRecovery|RecentDrafts|RaiseOpenFolder|RaiseOpenRemote|ProjectWindow(Geometry|StagedFrame)|"
             "WelcomeOpenFolder|WelcomeSSH|WelcomeRemoteDialog")
    check = ["go", "test", *tags, "-count=1"]
    if system in ("netbsd", "openbsd"):
        check += ["-v"]
        cases += ("|(Rename|Move|InlineRename|Duplicate|CopyDoesNotOverwrite|CommandNavigation|"
                  "BinaryHeaderOpen|ContainingFolder|Workflow|DetachedLaunch|Desktop).*")
    sp.check_call([*check, "-run", f"^Test({cases})$", "./cmd/quack"], env=env)
    root = Path("stage") / ("Quack.app" if system == "darwin" else "quack")
    base = root/"Contents/MacOS" if system == "darwin" else root
    base.mkdir(parents=True)
    exe = base / ("quack.exe" if system == "windows" else "quack")
    version = os.getenv("QUACK_VERSION")
    flags = "-s -w"
    if bundle_sdl:
        flags += " -r=$ORIGIN/quack-libs"
    if system == "windows":
        icon = windows_icon(root.parent, arch)
        flags += f" -H windowsgui -linkmode=external -extldflags={icon.as_posix()}"
    if version:
        if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version):
            raise ValueError("Invalid release version")
        flags += " -X main.appVersion=" + version
    sp.check_call(["go", "build", *tags, "-trimpath", "-ldflags", flags, "-o", exe, "./cmd/quack"],
                  env=env if bundle_sdl else None)
    if bundle_sdl:
        runtime = base / "quack-libs"
        runtime.mkdir()
        # Copy the real file under its SONAME, without the development symlinks.
        shutil.copy(lib / "libSDL3.so.0", runtime)
        linked = sp.check_output(["ldd", exe.resolve()], text=True)
        if str(runtime.resolve() / "libSDL3.so.0") not in linked:
            raise ValueError(f"{exe} did not load the packaged SDL3:\n{linked}")
    for name in ("quack-lsp", "quack-ext"):
        flags = "-s -w"
        if version and name == "quack-ext":
            flags += " -X main.appVersion=" + version
        helper = base / (name + (".exe" if system == "windows" else ""))
        sp.check_call(["go", "build", "-trimpath", "-ldflags", flags, "-o", helper, "./cmd/" + name])
    check_extensions(helper)
    docs = root
    if system == "windows":
        resources = sp.check_output(["llvm-readobj", "--coff-resources", exe], text=True)
        if "Type: GROUP_ICON" not in resources or "Type: ICON" not in resources:
            raise ValueError(f"Missing Windows application icon in {exe}")
        windows_dlls(exe, Path(os.environ["TOOLCHAIN"]), base)
    elif system == "darwin":
        docs = mac_app(root, version)
    else:
        shutil.copytree("cmd/quack/share", root / "share")
        shutil.copytree("assets/icons/quack/linux/hicolor", root / "share/icons/hicolor")
    if system in ("darwin", "windows"):
        ripgrep(base, arch)
    for doc in ("LICENSE", "THIRD_PARTY_NOTICES"):
        shutil.copy(doc, docs)
    dest.mkdir(exist_ok=True)
    name = dest / ("quack-" + target)
    if system == "darwin":
        package_app(root, name.with_suffix(".zip"))
    else:
        shutil.make_archive(str(name), "zip" if system == "windows" else "gztar", root.parent, root.name)
    if system == "linux":
        linux_packages(name, arch, version)


if __name__ == "__main__":
    build(sys.argv[1], Path("dist"))
