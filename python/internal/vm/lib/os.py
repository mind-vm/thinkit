import _files
from _files import fspath, PathLike, stat_result, cwd as getcwd
import os.path as path

name, sep, linesep, curdir, pardir, extsep, pathsep, altsep, devnull = 'posix', '/', '\n', '.', '..', '.', ':', None, '/dev/null'
error = OSError


def fsdecode(filename):
    filename = fspath(filename)
    return filename.decode() if isinstance(filename, bytes) else filename


def fsencode(filename):
    filename = fspath(filename)
    return filename if isinstance(filename, bytes) else filename.encode()


def stat(path, *, follow_symlinks=True):
    return _files.stat(path)


def lstat(path):
    return _files.stat(path)


def listdir(path='.'):
    return [n for n, _ in _files.listing(path)]


class DirEntry:
    def __init__(self, folder, name, folder_there):
        self.name = name
        self.path = path.join(folder, name)
        self._dir = folder_there

    def is_dir(self, *, follow_symlinks=True):
        return self._dir

    def is_file(self, *, follow_symlinks=True):
        return not self._dir

    def is_symlink(self):
        return False

    def stat(self, *, follow_symlinks=True):
        return _files.stat(self.path)

    def __fspath__(self):
        return self.path

    def __repr__(self):
        return f'<DirEntry {self.name!r}>'


class _Scan:
    def __init__(self, folder):
        self._it = iter([DirEntry(folder, n, d) for n, d in _files.listing(folder)])

    def __iter__(self):
        return self

    def __next__(self):
        return next(self._it)

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        self.close()

    def close(self):
        self._it = iter(())


def scandir(path='.'):
    return _Scan(fspath(path))


def walk(top, topdown=True, onerror=None, followlinks=False):
    top = fspath(top)
    try:
        entries = _files.listing(top)
    except OSError as e:
        if onerror is not None:
            onerror(e)
        return
    dirs = [n for n, d in entries if d]
    files = [n for n, d in entries if not d]
    if topdown:
        yield top, dirs, files
    for d in dirs:
        yield from walk(path.join(top, d), topdown, onerror, followlinks)
    if not topdown:
        yield top, dirs, files


def remove(path):
    _files.remove(path)


unlink = remove


def rename(src, dst):
    _files.rename(src, dst)


replace = rename


def renames(old, new):
    head, tail = path.split(new)
    if head and tail and not path.exists(head):
        makedirs(head)
    rename(old, new)


def mkdir(path, mode=0o777):
    _files.mkdir(path)


def makedirs(name, mode=0o777, exist_ok=False):
    head, tail = path.split(name)
    if not tail:
        head, tail = path.split(head)
    if head and tail and not path.exists(head):
        try:
            makedirs(head, exist_ok=exist_ok)
        except FileExistsError:
            pass
        if tail == '.':
            return
    try:
        _files.mkdir(name)
    except OSError:
        if not exist_ok or not path.isdir(name):
            raise


def rmdir(path):
    _files.rmdir(path)


def removedirs(name):
    rmdir(name)
    head, tail = path.split(name)
    if not tail:
        head, tail = path.split(head)
    while head and tail:
        try:
            rmdir(head)
        except OSError:
            break
        head, tail = path.split(head)
