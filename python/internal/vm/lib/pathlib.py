import re as _re
import _files
import os.path as _path


class UnsupportedOperation(NotImplementedError):
    pass


def _segment(pattern):
    """The regular expression for one segment of a glob."""
    out, i, n = '', 0, len(pattern)
    while i < n:
        c = pattern[i]
        i += 1
        if c == '*':
            out += '[^/]*'
        elif c == '?':
            out += '[^/]'
        elif c == '[':
            j = i + 1 if pattern[i:i + 1] == '!' else i
            if pattern[j:j + 1] == ']':
                j += 1
            j = pattern.find(']', j)
            if j < 0:
                out += '\\['
                continue
            body = pattern[i:j].replace('\\', '\\\\')
            i = j + 1
            if body[0] == '!':
                body = '^' + body[1:]
            elif body[0] in '^[':
                body = '\\' + body
            out += '[' + body + ']'
        else:
            out += _re.escape(c)
    return _re.compile(out)


class _Parents:
    def __init__(self, path):
        self._list = []
        p = path.parent
        while p != path:
            self._list.append(p)
            path, p = p, p.parent

    def __len__(self):
        return len(self._list)

    def __getitem__(self, i):
        return tuple(self._list[i]) if isinstance(i, slice) else self._list[i]

    def __iter__(self):
        return iter(self._list)

    def __repr__(self):
        return '<PosixPath.parents>'


class PurePosixPath(_files.PathLike):
    def __init__(self, *args):
        path = ''
        for a in args:
            if isinstance(a, PurePosixPath):
                a = a._p
            else:
                a = _files.fspath(a)
                if not isinstance(a, str):
                    raise TypeError(f"argument should be a str or an os.PathLike object where __fspath__ returns a str, not {type(a).__name__!r}")
            path = _path.join(path, a) if path else a
        _, root, rest = _path.splitroot(path)
        self._p = root + '/'.join([c for c in rest.split('/') if c and c != '.']) or '.'

    def with_segments(self, *args):
        return type(self)(*args)

    def __str__(self):
        return self._p

    __fspath__ = __str__

    def as_posix(self):
        return self._p

    def __repr__(self):
        return f'{type(self).__name__}({self._p!r})'

    def __bytes__(self):
        return self._p.encode()

    def __hash__(self):
        return hash(self._p)

    def __eq__(self, other):
        return self._p == other._p if isinstance(other, PurePosixPath) else NotImplemented

    def __lt__(self, other):
        return self._p.split('/') < other._p.split('/') if isinstance(other, PurePosixPath) else NotImplemented

    def __le__(self, other):
        return self._p.split('/') <= other._p.split('/') if isinstance(other, PurePosixPath) else NotImplemented

    def __gt__(self, other):
        return self._p.split('/') > other._p.split('/') if isinstance(other, PurePosixPath) else NotImplemented

    def __ge__(self, other):
        return self._p.split('/') >= other._p.split('/') if isinstance(other, PurePosixPath) else NotImplemented

    def __truediv__(self, key):
        try:
            return self.with_segments(self, key)
        except TypeError:
            return NotImplemented

    def __rtruediv__(self, key):
        try:
            return self.with_segments(key, self)
        except TypeError:
            return NotImplemented

    def joinpath(self, *args):
        return self.with_segments(self, *args)

    @property
    def drive(self):
        return ''

    @property
    def root(self):
        return _path.splitroot(self._p)[1]

    anchor = root

    @property
    def _names(self):
        rest = _path.splitroot(self._p)[2]
        return rest.split('/') if rest and rest != '.' else []

    @property
    def parts(self):
        return (self.root, *self._names) if self.root else tuple(self._names)

    @property
    def name(self):
        names = self._names
        return names[-1] if names else ''

    @property
    def suffix(self):
        name = self.name.lstrip('.')
        i = name.rfind('.')
        return name[i:] if i > 0 else ''

    @property
    def suffixes(self):
        return ['.' + s for s in self.name.lstrip('.').split('.')[1:]]

    @property
    def stem(self):
        name, suffix = self.name, self.suffix
        return name[:len(name) - len(suffix)]

    @property
    def parent(self):
        names = self._names
        return self.with_segments(self.root + '/'.join(names[:-1])) if names else self

    @property
    def parents(self):
        return _Parents(self)

    def is_absolute(self):
        return self._p.startswith('/')

    def with_name(self, name):
        if not self.name:
            raise ValueError(f'{self!r} has an empty name')
        if not name or '/' in name or name == '.':
            raise ValueError(f'Invalid name {name!r}')
        return self.with_segments(self.root + '/'.join([*self._names[:-1], name]))

    def with_stem(self, stem):
        suffix = self.suffix
        if not stem and suffix:
            raise ValueError(f'{self!r} has a non-empty suffix')
        return self.with_name(stem + suffix)

    def with_suffix(self, suffix):
        if not self.stem:
            raise ValueError(f'{self!r} has an empty name')
        if suffix and not suffix.startswith('.'):
            raise ValueError(f'Invalid suffix {suffix!r}')
        return self.with_name(self.stem + suffix)

    def relative_to(self, other, *, walk_up=False):
        other = self.with_segments(other)
        a, b = other.parts, self.parts
        for step in range(len(a) + 1):
            head = a[:len(a) - step]
            if b[:len(head)] == head and other.root == self.root:
                break
            if not walk_up:
                raise ValueError(f'{self._p!r} is not in the subpath of {other._p!r}')
            if a[len(a) - step - 1] == '..':
                raise ValueError(f"'..' segment in {other._p!r} cannot be walked")
        else:
            raise ValueError(f'{self._p!r} and {other._p!r} have different anchors')
        return self.with_segments(*['..'] * step, *b[len(head):])

    def is_relative_to(self, other):
        other = self.with_segments(other)
        return self.root == other.root and self.parts[:len(other.parts)] == other.parts

    def match(self, path_pattern, *, case_sensitive=None):
        pattern = self.with_segments(path_pattern)
        want, have = pattern.parts, self.parts
        if not want:
            raise ValueError('empty pattern')
        if len(want) > len(have) or len(want) < len(have) and pattern.root:
            return False
        return all(_segment(w).fullmatch(h) for w, h in zip(reversed(want), reversed(have)))

    def full_match(self, pattern, *, case_sensitive=None):
        return _full(self.with_segments(pattern).parts, self.parts)


def _full(want, have):
    if not want:
        return not have
    if want[0] == '**':
        return any(_full(want[1:], have[i:]) for i in range(len(have) + 1))
    return bool(have) and _segment(want[0]).fullmatch(have[0]) is not None and _full(want[1:], have[1:])


class PosixPath(PurePosixPath):
    @classmethod
    def cwd(cls):
        return cls(_files.cwd())

    @classmethod
    def home(cls):
        raise RuntimeError('Could not determine home directory.')

    def expanduser(self):
        return self

    def stat(self, *, follow_symlinks=True):
        return _files.stat(self._p)

    lstat = stat

    def exists(self, *, follow_symlinks=True):
        return _path.exists(self._p)

    def is_file(self, *, follow_symlinks=True):
        return _path.isfile(self._p)

    def is_dir(self, *, follow_symlinks=True):
        return _path.isdir(self._p)

    def is_symlink(self):
        return False

    def samefile(self, other_path):
        return _path.samefile(self._p, other_path)

    def absolute(self):
        return self if self.is_absolute() else self.with_segments(_files.cwd(), self)

    def resolve(self, strict=False):
        return self.with_segments(_path.realpath(self._p, strict=strict))

    def open(self, mode='r', buffering=-1, encoding=None, errors=None, newline=None):
        return _files.File(self, mode, encoding, errors, newline)

    def read_text(self, encoding=None, errors=None, newline=None):
        with self.open('r', -1, encoding, errors, newline) as f:
            return f.read()

    def read_bytes(self):
        return _files.read(self._p)

    def write_text(self, data, encoding=None, errors=None, newline=None):
        if not isinstance(data, str):
            raise TypeError(f'data must be str, not {type(data).__name__}')
        with self.open('w', -1, encoding, errors, newline) as f:
            return f.write(data)

    def write_bytes(self, data):
        with self.open('wb') as f:
            return f.write(data)

    def touch(self, mode=0o666, exist_ok=True):
        if self.exists():
            if not exist_ok:
                raise FileExistsError(17, 'File exists', self._p)
            return
        self.open('x').close()

    def unlink(self, missing_ok=False):
        try:
            _files.remove(self._p)
        except FileNotFoundError:
            if not missing_ok:
                raise

    def rmdir(self):
        _files.rmdir(self._p)

    def mkdir(self, mode=0o777, parents=False, exist_ok=False):
        try:
            _files.mkdir(self._p)
        except FileNotFoundError:
            if not parents or self.parent == self:
                raise
            self.parent.mkdir(parents=True, exist_ok=True)
            self.mkdir(mode, parents=False, exist_ok=exist_ok)
        except OSError:
            if not exist_ok or not self.is_dir():
                raise

    def rename(self, target):
        _files.rename(self._p, target)
        return target if isinstance(target, PurePosixPath) else self.with_segments(target)

    replace = rename

    def iterdir(self):
        return iter([self / n for n, _ in _files.listing(self._p)])

    def glob(self, pattern, *, case_sensitive=None, recurse_symlinks=False):
        pattern = _files.fspath(pattern)
        if pattern.startswith('/'):
            raise NotImplementedError('Non-relative patterns are unsupported')
        parts = [p for p in pattern.split('/') if p and p != '.']
        if not parts:
            raise ValueError(f'Unacceptable pattern: {pattern!r}')
        while '**' in parts and parts[parts.index('**') + 1:][:1] == ['**']:
            parts.remove('**')
        return self._glob(parts, pattern.endswith('/'))

    def _glob(self, parts, only_dirs):
        if self.is_dir():
            yield from _select(self, parts, only_dirs)

    def rglob(self, pattern, *, case_sensitive=None, recurse_symlinks=False):
        pattern = _files.fspath(pattern)
        if pattern.startswith('/'):
            raise NotImplementedError('Non-relative patterns are unsupported')
        return self.glob('**/' + pattern)

    def walk(self, top_down=True, on_error=None, follow_symlinks=False):
        try:
            entries = _files.listing(self._p)
        except OSError as e:
            if on_error is not None:
                on_error(e)
            return
        dirs, files = [n for n, d in entries if d], [n for n, d in entries if not d]
        if top_down:
            yield self, dirs, files
        for d in dirs:
            yield from (self / d).walk(top_down, on_error)
        if not top_down:
            yield self, dirs, files


def _select(folder, parts, only_dirs):
    first, rest = parts[0], parts[1:]
    if first == '..':
        up = folder / '..'
        yield from _select(up, rest, only_dirs) if rest else iter([up])
        return
    entries = _files.listing(folder)
    if first == '**':
        # The folder itself and all below; at the end also the files.
        if rest:
            yield from _select(folder, rest, only_dirs)
        else:
            yield folder
        for n, d in entries:
            if d:
                yield from _select(folder / n, parts, only_dirs)
            elif not rest and not only_dirs:
                yield folder / n
        return
    want = _segment(first)
    for n, d in entries:
        if want.fullmatch(n) is None:
            continue
        if rest:
            if d:
                yield from _select(folder / n, rest, only_dirs)
        elif d or not only_dirs:
            yield folder / n


PurePath, Path = PurePosixPath, PosixPath
