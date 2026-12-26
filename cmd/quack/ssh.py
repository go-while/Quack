"""Quack's stdio helper. Executed by python3 -I -S over SSH, never installed."""
import base64
import errno
import json
import os
import re
import select
import stat
import sys
import time
from contextlib import contextmanager

src, dst = sys.stdin.buffer, sys.stdout.buffer
directory = os.O_DIRECTORY | os.O_NOFOLLOW


def send(**fields):
    dst.write(json.dumps(fields, separators=(",", ":")).encode() + b"\n")
    dst.flush()


def metadata(st):
    if not stat.S_ISREG(st.st_mode):
        raise ValueError("Only regular files can be opened over SSH")
    return dict(Rev=f"{st.st_dev}:{st.st_ino}:{st.st_ctime_ns}:{st.st_mtime_ns}:{st.st_size}",
                Size=st.st_size, Mtime=st.st_mtime_ns)


def info(parent, name):
    return os.stat(name, dir_fd=parent, follow_symlinks=False)


@contextmanager
def target(name, create=False):
    parts = name.split("/")
    if any(p in ("", ".", "..", ".git") for p in parts):
        raise ValueError("Invalid project path")
    fd = os.open(".", directory)
    try:
        # Keep each directory pinned. A symlink swap cannot redirect a write.
        for part in parts[:-1]:
            if create:
                try:
                    os.mkdir(part, dir_fd=fd)
                except FileExistsError:
                    pass
            child = os.open(part, directory, dir_fd=fd)
            os.close(fd)
            fd = child
        yield fd, parts[-1]
    finally:
        os.close(fd)


def entries(fd, prefix, expanded):
    rows = []
    with os.scandir(fd) as items:
        for item in items:
            if item.name == ".git" or not valid_name(item.name):
                continue
            is_dir = item.is_dir(follow_symlinks=False)
            if is_dir or item.is_file(follow_symlinks=False):
                rows.append((not is_dir, item.name))
    for file, base in sorted(rows):
        name = prefix + base
        yield dict(Name=name, Dir=not file, Depth=prefix.count("/"))
        if not file and name in expanded:
            try:
                child = os.open(base, directory, dir_fd=fd)
            except OSError:
                # One unreadable folder must not hide the rest of the project.
                continue
            try:
                yield from entries(child, name + "/", expanded)
            finally:
                os.close(child)


def valid_name(name):
    # A surrogate-escaped filename cannot round-trip through Go's JSON codec.
    return all(not 0xdc80 <= ord(c) <= 0xdcff for c in name)


def reader(fd, base):
    metadata(info(fd, base))
    return os.fdopen(os.open(base, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=fd), "rb")


def transfer(source, dest, size):
    while size:
        data = source.read(min(size, 256 * 1024))
        if not data:
            raise EOFError("Interrupted file transfer")
        if dest.write(data) != len(data):
            raise OSError("Short file write")
        size -= len(data)


def preserve(parent, base, old, fd):
    st = os.fstat(fd)
    if (st.st_uid, st.st_gid) != (old.st_uid, old.st_gid):
        os.fchown(fd, old.st_uid, old.st_gid)
    os.fchmod(fd, stat.S_IMODE(old.st_mode))
    if hasattr(os, "listxattr"):
        with reader(parent, base) as original:
            source = original.fileno()
            try:
                names = os.listxattr(source)
            except OSError as e:
                if e.errno == errno.ENOTSUP:
                    return
                raise
            inherited = os.listxattr(fd)
            if "system.posix_acl_access" in inherited and "system.posix_acl_access" not in names:
                os.removexattr(fd, "system.posix_acl_access")
            for name in names:
                data = os.getxattr(source, name)
                if name not in inherited or os.getxattr(fd, name) != data:
                    os.setxattr(fd, name, data)


def write_linked(parent, base, old, staged, check):
    backup = ".quack-original-" + os.urandom(12).hex()
    fd = os.open(backup, os.O_RDWR | os.O_EXCL | os.O_CREAT, 0o600, dir_fd=parent)
    try:
        with os.fdopen(fd, "w+b") as original:
            with reader(parent, base) as f:
                transfer(f, original, old.st_size)
            original.flush()
            os.fsync(fd)
            check()
            out = os.open(base, os.O_WRONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=parent)
            with os.fdopen(out, "wb", buffering=0) as dest:
                if metadata(os.fstat(out)) != metadata(old):
                    raise ValueError("Remote file changed before saving")

                def overwrite(source):
                    source.seek(0)
                    dest.seek(0)
                    transfer(source, dest, os.fstat(source.fileno()).st_size)
                    dest.truncate()
                    if old.st_mode & (stat.S_ISUID | stat.S_ISGID):
                        os.fchmod(out, stat.S_IMODE(old.st_mode))
                    os.fsync(out)

                try:
                    overwrite(staged)
                except OSError:
                    try:
                        overwrite(original)
                    except OSError as error:
                        path, backup = backup, None
                        raise ValueError("Rollback failed, original kept in " + path) from error
                    raise
    finally:
        if backup:
            os.unlink(backup, dir_fd=parent)


def save(parent, base, q):
    def check():
        st = info(parent, base)
        if metadata(st)["Rev"] != q["Rev"]:
            raise ValueError("Remote file changed · Ctrl+R to reload and recover edits")
        return st

    old = None if q["Op"] == "newContent" else check()
    tmp = ".quack-" + os.urandom(12).hex()
    fd = os.open(tmp, os.O_RDWR | os.O_EXCL | os.O_CREAT, 0o600, dir_fd=parent)
    try:
        with os.fdopen(fd, "w+b") as f:
            send()
            try:
                transfer(src, f, q.get("Size", 0))
            except OSError as e:
                # The remaining upload is binary data, never another request.
                # Close now, or writing out the buffer raises OSError again.
                try:
                    f.close()
                except OSError:
                    pass
                raise EOFError(str(e)) from e
            f.flush()
            linked = old and old.st_nlink > 1
            if old and not linked:
                try:
                    preserve(parent, base, old, fd)
                except PermissionError:
                    # Only the owner can recreate the file with its metadata.
                    linked = True
            if not old:
                # Do not keep the private mode of the temporary file.
                mask = os.umask(0)
                os.umask(mask)
                os.fchmod(fd, 0o666 & ~mask)
            os.fsync(fd)
            if linked:
                write_linked(parent, base, old, f, check)
        if linked:
            os.unlink(tmp, dir_fd=parent)
        elif old:
            check()
            os.replace(tmp, base, src_dir_fd=parent, dst_dir_fd=parent)
        else:
            os.link(tmp, base, src_dir_fd=parent, dst_dir_fd=parent)
            os.unlink(tmp, dir_fd=parent)
    except BaseException:
        os.unlink(tmp, dir_fd=parent)
        raise
    send(**metadata(info(parent, base)))


def rename(parent, base, to):
    if "/" in to or to in ("", ".", "..", ".git"):
        raise ValueError("Invalid name")
    # Python's os.rename silently replaces the destination on Unix.
    import ctypes
    renameat2 = getattr(ctypes.CDLL(None, use_errno=True), "renameat2", None)
    if renameat2 is None:
        raise ValueError("The SSH server does not support exclusive rename")
    old = info(parent, base)
    if not (stat.S_ISDIR(old.st_mode) or stat.S_ISREG(old.st_mode)):
        raise ValueError("Only files and folders can be renamed")
    if renameat2(parent, os.fsencode(base), parent, os.fsencode(to), 1):
        err = ctypes.get_errno()
        raise OSError(err, os.strerror(err))
    if stat.S_ISREG(old.st_mode):
        new = info(parent, to)
        if os.path.samestat(old, new) and old.st_mtime_ns == new.st_mtime_ns and old.st_size == new.st_size:
            send(OldRev=metadata(old)["Rev"], **metadata(new))
            return
    send()


def search(q):
    opts = q.get("Options", {})
    scope = opts.get("Folder", "")
    query = q.get("Query", "")
    needle = query.encode()
    whole, fold = opts.get("WholeWord"), opts.get("IgnoreCase")
    regex = opts.get("Regexp")
    if regex:
        # Go's word classes and boundaries are ASCII, too.
        flags = 0 if any(ord(c) > 127 for c in query) else re.A
        pattern = re.compile("(?:%s)%s" % (query, r"(?=$|[^\w]|[^\x00-\x7f])" if whole else ""), flags)
    elif whole or fold:
        pattern = re.compile(re.escape(query), re.I if fold else 0)

    def word(c):
        return c == "_" or c.isalpha() or c.isdecimal()

    def matches(line):
        if not (whole or fold or regex):
            at = line.find(needle)
            while at >= 0:
                yield at, len(needle)
                at = line.find(needle, at + len(needle))
            return
        if regex:
            line = line.rstrip(b"\r\n")
        text = line.decode("utf8", "surrogateescape")
        pos = byte = last = 0
        while True:
            hit = pattern.search(text, pos)
            if hit is None:
                return
            a, b = hit.span()
            if a == b:
                if a == len(text):
                    return
                pos = a + 1
                continue
            # Python re.I also folds Turkish dotted and dotless i into I.
            if (whole and ((a and word(text[a-1])) or (b < len(text) and word(text[b])))) or (
                    fold and not regex and hit[0].casefold() != query.casefold()):
                pos = a + 1
                continue
            byte += len(text[last:a].encode("utf8", "surrogateescape"))
            size = len(hit[0].encode("utf8", "surrogateescape"))
            yield byte, size
            byte += size
            last = pos = b

    for folder, dirs, names, fd in os.fwalk("."):
        path = folder[2:]
        dirs[:] = sorted(d for d in dirs if not d.startswith(".") and d != "node_modules" and valid_name(d))
        if scope and path != scope and not path.startswith(scope + "/"):
            dirs[:] = [d for d in dirs if (scope + "/").startswith(os.path.join(path, d) + "/")]
            continue
        for base in sorted(names):
            if base.startswith(".") or not valid_name(base):
                continue
            name = os.path.join(folder, base)[2:]
            try:
                st = info(fd, base)
                if not stat.S_ISREG(st.st_mode):
                    continue
                if not needle:
                    send(Name=name, Offset=-1)
                    continue
                if st.st_size > 8 * 1024 * 1024:
                    continue
                with reader(fd, base) as f:
                    if b"\0" in f.peek(8192):
                        continue
                    if f.peek(3).startswith(b"\xef\xbb\xbf"):
                        f.read(3)
                    offset = 0
                    for number, line in enumerate(f, 1):
                        for i, size in matches(line):
                            start = max(0, i - q["Before"])
                            preview = line[start:start + q["Window"]]
                            send(Name=name, Offset=offset + i, Length=size, Line=number,
                                 PreviewAt=i - start, Preview=base64.b64encode(preview).decode("ascii"))
                        offset += len(line)
            except (FileNotFoundError, PermissionError):
                continue
    send(Done=True)


seen = {}  # what the client was last told about
poll = 2  # seconds between checks without help from inotify


def mark(name, arm=None):
    # Any name inside a folder pins that folder.
    try:
        with target(name) as (fd, base):
            if arm:
                arm(fd)
            st = os.fstat(fd) if arm else info(fd, base)
    except (OSError, ValueError):
        return None
    return st.st_dev, st.st_ino, st.st_mtime_ns, st.st_ctime_ns, st.st_nlink, st.st_size


def watch(q):
    """Report changes in these folders and files until the next request."""
    files = q.get("Files", [])[:4096]
    folders = list(dict.fromkeys(["", *map(os.path.dirname, files), *q.get("Expanded", [])]))[:4096]
    # The next request may already be in the buffer, where select cannot see it.
    os.set_blocking(src.fileno(), False)
    try:
        if src.peek(1):
            return
    finally:
        os.set_blocking(src.fileno(), True)
    inputs = [src]
    try:
        import ctypes
        libc = ctypes.CDLL(None)
        wake = libc.inotify_init1(os.O_NONBLOCK | os.O_CLOEXEC)
        if wake >= 0:
            inputs.append(wake)
    except Exception:
        pass  # polling also works on its own

    def arm(fd):
        # Everything but reads and unfinished writes. inotify only wakes the
        # loop, so a folder it cannot watch is still polled.
        if len(inputs) > 1:
            libc.inotify_add_watch(wake, b"/proc/self/fd/%d" % fd, 0x1000fcc)

    try:
        while True:
            os.chdir(q["Root"])  # it may have been replaced
            # Arm before reading, so no change falls in between.
            now = {name + "/": mark(os.path.join(name, "x"), arm) for name in folders}
            now.update((name, mark(name)) for name in files)
            changed = any(seen.get(name, 0) != value for name, value in now.items())
            seen.clear()
            seen.update(now)
            if changed:
                send(Changed=True)
                # A busy folder must not keep the client refreshing.
                if select.select([src], [], [], 0.8)[0]:
                    return
            ready = select.select(inputs, [], [], poll)[0]
            if src in ready:
                return  # a request, or the client is gone
            if ready:
                time.sleep(0.2)  # merge a burst
                os.read(wake, 1 << 16)
    finally:
        for fd in inputs[1:]:
            os.close(fd)


def handle(q):
    op = q["Op"]
    if op == "watch":
        watch(q)
        return
    if op == "list":
        fd = os.open(".", directory)
        try:
            send(Rows=list(entries(fd, "", set(q.get("Expanded", [])))))
        finally:
            os.close(fd)
        return
    if op == "search":
        search(q)
        return
    if op == "stats":
        files = {}
        for name in q.get("Files", []):
            try:
                with target(name) as (parent, base):
                    files[name] = metadata(info(parent, base))
            except (OSError, ValueError) as error:
                files[name] = dict(Error=str(error), Missing=isinstance(error, FileNotFoundError))
        send(Files=files)
        return
    with target(q["Name"], q.get("Parents", False)) as (parent, base):
        if op == "stat":
            send(**metadata(info(parent, base)))
        elif op == "read":
            with reader(parent, base) as f:
                before = metadata(os.fstat(f.fileno()))
                send(**before)
                if before["Size"] > q["Limit"]:
                    return
                try:
                    transfer(f, dst, before["Size"])
                except OSError as e:
                    raise EOFError(str(e)) from e
                if metadata(os.fstat(f.fileno())) != before:
                    raise ValueError("Remote file changed during download")
                send(**before)
        elif op in ("save", "newContent"):
            save(parent, base, q)
        elif op == "newFolder":
            os.mkdir(base, dir_fd=parent)
            send()
        elif op == "newFile":
            os.close(os.open(base, os.O_WRONLY | os.O_EXCL | os.O_CREAT, 0o666, dir_fd=parent))
            send()
        elif op == "rename":
            rename(parent, base, q["To"])
        else:
            raise ValueError("Invalid project request")


for line in src:
    try:
        request = json.loads(line)
        os.chdir(request["Root"])
        handle(request)
    except (OSError, ValueError, re.error) as error:
        send(Error=str(error), Missing=isinstance(error, FileNotFoundError))
