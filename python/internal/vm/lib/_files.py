# Files of a script. The application provides them as the module _fs, see
# Host.Files; without it everything here but fspath raises an error.
import io as _io

try:
    import _fs
except ImportError:
    _fs = None

# Files opened for writing. A script may forget to close them, and CPython
# writes them all the same: the program calls sync before it passes control to
# the application, and at the end.
writing = []


def fspath(path):
    if isinstance(path, (str, bytes)):
        return path
    f = getattr(type(path), '__fspath__', None)
    if f is None:
        raise TypeError(f'expected str, bytes or os.PathLike object, not {type(path).__name__}')
    return f(path)


class PathLike:
    pass


def _name(path):
    path = fspath(path)
    return path.decode() if isinstance(path, bytes) else path


def _call(name, *args):
    if _fs is None:
        raise NotImplementedError('this sandbox has no files')
    kind, *rest = getattr(_fs, name)(*args)
    if not kind:
        return rest[0]
    raise _errors[kind](*rest)


_errors = {e.__name__: e for e in (OSError, FileNotFoundError, FileExistsError, IsADirectoryError, NotADirectoryError, PermissionError)}


def outside(path):
    return _call('outside', _name(path))


def sync(path=None):
    for f in list(writing):
        if path is None or f._path == path:
            f._save()


class stat_result:
    def __init__(self, d):
        self.is_dir = d['dir']
        self.is_file = not d['dir']
        self.st_mode = 0o40755 if d['dir'] else 0o100644
        self.st_size = d['size']
        self.st_mtime = self.st_atime = self.st_ctime = d['mtime']
        self.st_mtime_ns = self.st_atime_ns = self.st_ctime_ns = int(d['mtime'] * 1_000_000_000)
        self.st_nlink, self.st_uid, self.st_gid, self.st_ino, self.st_dev = 1, 0, 0, 0, 0

    def __repr__(self):
        return f'os.stat_result(st_mode={self.st_mode}, st_size={self.st_size}, st_mtime={self.st_mtime})'


def cwd():
    return _call('cwd')


def stat(path):
    path = _name(path)
    sync(path)
    return stat_result(_call('stat', path))


def listing(path):
    """The entries of a directory: (name, is it a directory)."""
    return [(d['name'], d['dir']) for d in _call('list', _name(path))]


def read(path):
    path = _name(path)
    sync(path)
    return _call('read', path)


def write(path, data):
    _call('write', _name(path), data)


def remove(path):
    path = _name(path)
    sync(path)
    _call('remove', path)


def rmdir(path):
    _call('rmdir', _name(path))


def mkdir(path):
    _call('mkdir', _name(path))


def rename(src, dst):
    src = _name(src)
    sync(src)
    _call('rename', src, _name(dst))


class File:
    def __init__(self, path, mode, encoding, errors, newline):
        kinds = [c for c in mode if c in 'rwax']
        if len(set(mode)) != len(mode) or set(mode) - set('rwaxbt+'):
            raise ValueError(f'invalid mode: {mode!r}')
        if len(kinds) != 1:
            raise ValueError('must have exactly one of create/read/write/append mode')
        self._binary = 'b' in mode
        if self._binary:
            if 't' in mode:
                raise ValueError("can't have text and binary mode at once")
            if encoding is not None:
                raise ValueError("binary mode doesn't take an encoding argument")
            if errors is not None:
                raise ValueError("binary mode doesn't take an errors argument")
            if newline is not None:
                raise ValueError("binary mode doesn't take a newline argument")
        if newline not in (None, '', '\n', '\r', '\r\n'):
            raise ValueError(f'illegal newline value: {newline!r}')
        kind = kinds[0]
        self.name, self.mode = path, mode
        self.encoding, self.errors, self.newlines = encoding or 'utf-8', errors or 'strict', None
        self._path, self._newline = _name(path), newline
        self._reads, self._writes = kind == 'r' or '+' in mode, kind != 'r' or '+' in mode
        self._append = kind == 'a'
        self._dirty = False
        self.closed = False
        data = b''
        if kind == 'r':
            data = read(self._path)
        else:
            sync(self._path)
            try:
                info = stat_result(_call('stat', self._path))
            except FileNotFoundError:
                info = None
                parent = self._path.rstrip('/').rpartition('/')
                if parent[0]:
                    try:
                        _call('stat', parent[0])
                    except FileNotFoundError:
                        raise FileNotFoundError(2, 'No such file or directory', self._path) from None
            if info is not None and info.is_dir:
                raise IsADirectoryError(21, 'Is a directory', self._path)
            if info is not None and kind == 'x':
                raise FileExistsError(17, 'File exists', self._path)
            if info is not None and kind == 'a':
                data = read(self._path)
            # It is there and empty from now on, even if nothing is written.
            self._dirty = kind != 'a' or info is None
        if self._binary:
            self._buf = _io.BytesIO(data)
        else:
            text = data.decode(self.encoding, self.errors)
            if newline is None:
                text = text.replace('\r\n', '\n').replace('\r', '\n')
            self._buf = _io.StringIO(text, newline='')
        if self._append:
            self._buf.seek(0, 2)
        if self._writes:
            writing.append(self)

    def _check(self, allowed=True, what=''):
        if self.closed:
            raise ValueError('I/O operation on closed file.')
        if not allowed:
            raise _io.UnsupportedOperation(what)

    def _save(self):
        if not self._dirty:
            return
        # First, so that a refused write is not tried again at the end.
        self._dirty = False
        data = self._buf.getvalue()
        if not self._binary:
            if self._newline in ('\r', '\r\n'):
                data = data.replace('\n', self._newline)
            data = data.encode(self.encoding, self.errors)
        write(self._path, data)

    def read(self, size=-1, /):
        self._check(self._reads, 'not readable')
        return self._buf.read(-1 if size is None else size)

    def readline(self, size=-1, /):
        self._check(self._reads, 'not readable')
        return self._buf.readline(size)

    def readlines(self, hint=-1, /):
        self._check(self._reads, 'not readable')
        return self._buf.readlines(hint)

    def write(self, data, /):
        self._check(self._writes, 'not writable')
        if not self._binary and not isinstance(data, str):
            raise TypeError(f'write() argument must be str, not {type(data).__name__}')
        if self._append:
            self._buf.seek(0, 2)
        n = self._buf.write(data)
        self._dirty = True
        return n

    def writelines(self, lines, /):
        for line in lines:
            self.write(line)

    def seek(self, pos, whence=0, /):
        self._check()
        return self._buf.seek(pos, whence)

    def tell(self):
        self._check()
        return self._buf.tell()

    def truncate(self, size=None, /):
        self._check(self._writes, 'File not open for writing')
        self._dirty = True
        return self._buf.truncate(size)

    def flush(self):
        self._check()
        self._save()

    def close(self):
        if self.closed:
            return
        try:
            self._save()
        finally:
            self.closed = True
            if self in writing:
                writing.remove(self)

    def readable(self):
        self._check()
        return self._reads

    def writable(self):
        self._check()
        return self._writes

    def seekable(self):
        self._check()
        return True

    def isatty(self):
        return False

    def fileno(self):
        raise _io.UnsupportedOperation('fileno')

    def __iter__(self):
        self._check(self._reads, 'not readable')
        return self

    def __next__(self):
        line = self.readline()
        if not line:
            raise StopIteration
        return line

    def __enter__(self):
        self._check()
        return self

    def __exit__(self, *exc):
        self.close()

    def __repr__(self):
        if self._binary:
            return f'<_io.BufferedReader name={self.name!r}>' if self._reads else f'<_io.BufferedWriter name={self.name!r}>'
        return f'<_io.TextIOWrapper name={self.name!r} mode={self.mode!r} encoding={self.encoding!r}>'


def open(file, mode='r', buffering=-1, encoding=None, errors=None, newline=None, closefd=True, opener=None):
    if isinstance(file, int):
        raise OSError(9, 'Bad file descriptor')
    _name(file)
    return File(file, mode, encoding, errors, newline)
