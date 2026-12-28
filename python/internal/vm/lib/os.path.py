import re as _re
import _files

sep, curdir, pardir, extsep, pathsep, altsep, defpath, devnull = '/', '.', '..', '.', ':', None, '/bin:/usr/bin', '/dev/null'
supports_unicode_filenames = False


_fspath = _files.fspath


def normcase(s):
    return _fspath(s)


def isabs(s):
    return _fspath(s).startswith('/')


def join(a, /, *p):
    path = _fspath(a)
    for b in p:
        if not isinstance(b, str):
            if getattr(type(b), '__fspath__', None) is None:
                raise TypeError(f'join() argument must be str, bytes, or os.PathLike object, not {type(b).__name__!r}')
            b = _fspath(b)
        if b.startswith('/') or not path:
            path = b
        elif path.endswith('/'):
            path += b
        else:
            path += '/' + b
    return path


def split(p):
    p = _fspath(p)
    i = p.rfind('/') + 1
    head, tail = p[:i], p[i:]
    if head and head != '/' * len(head):
        head = head.rstrip('/')
    return head, tail


def splitext(p):
    p = _fspath(p)
    slash, dot = p.rfind('/'), p.rfind('.')
    if dot > slash:
        i = slash + 1
        while i < dot:
            if p[i] != '.':
                return p[:dot], p[dot:]
            i += 1
    return p, ''


def splitdrive(p):
    return '', _fspath(p)


def splitroot(p):
    p = _fspath(p)
    if not p.startswith('/'):
        return '', '', p
    if p[1:2] != '/' or p[2:3] == '/':
        return '', '/', p[1:]
    return '', p[:2], p[2:]


def basename(p):
    p = _fspath(p)
    return p[p.rfind('/') + 1:]


def dirname(p):
    return split(p)[0]


def commonprefix(m):
    if not m:
        return ''
    if not isinstance(m[0], (list, tuple)):
        m = tuple(map(_fspath, m))
    a, b = min(m), max(m)
    for i, c in enumerate(a):
        if c != b[i]:
            return a[:i]
    return a


def normpath(path):
    path = _fspath(path)
    if not path:
        return '.'
    _, root, rest = splitroot(path)
    out = []
    for c in rest.split('/'):
        if not c or c == '.':
            continue
        if c != '..' or not root and not out or out and out[-1] == '..':
            out.append(c)
        elif out:
            out.pop()
    return root + '/'.join(out) or '.'


def abspath(path):
    path = _fspath(path)
    if not path.startswith('/'):
        path = join(_files.cwd(), path)
    return normpath(path)


def realpath(filename, /, *, strict=False):
    path = abspath(filename)
    if strict:
        _files.stat(path)
    return path


def relpath(path, start=None):
    path = _fspath(path)
    if not path:
        raise ValueError('no path specified')
    start = '.' if start is None else _fspath(start)
    if not path.startswith('/') and not start.startswith('/') and '..' not in normpath(start).split('/'):
        # The same for every current directory, so none is needed.
        a, b = normpath('/' + start), normpath(path)
        if b.split('/')[0] != '..':
            b = normpath('/' + path)
        else:
            a, b = abspath(start), abspath(path)
    else:
        a, b = abspath(start), abspath(path)
    a, b = [x for x in a.split('/') if x], [x for x in b.split('/') if x]
    i = 0
    while i < len(a) and i < len(b) and a[i] == b[i]:
        i += 1
    return '/'.join(['..'] * (len(a) - i) + b[i:]) or '.'


def commonpath(paths):
    paths = tuple(map(_fspath, paths))
    if not paths:
        raise ValueError('commonpath() arg is an empty sequence')
    if len({p.startswith('/') for p in paths}) != 1:
        raise ValueError("Can't mix absolute and relative paths")
    parts = [[c for c in p.split('/') if c and c != '.'] for p in paths]
    a, b = min(parts), max(parts)
    common = a
    for i, c in enumerate(a):
        if c != b[i]:
            common = a[:i]
            break
    return ('/' if paths[0].startswith('/') else '') + '/'.join(common)


def expanduser(path):
    return _fspath(path)


def _info(path):
    try:
        return _files.stat(path)
    except PermissionError:
        # False would say that there is no such file, and nobody looked.
        if _files.outside(path):
            raise
        return None
    except (OSError, ValueError):
        return None


def exists(path):
    return _info(path) is not None


lexists = exists


def isfile(path):
    s = _info(path)
    return s is not None and s.is_file


def isdir(s, /):
    s = _info(s)
    return s is not None and s.is_dir


def islink(path):
    return False


def ismount(path):
    return False


def getsize(filename, /):
    return _files.stat(filename).st_size


def getmtime(filename, /):
    return _files.stat(filename).st_mtime


def samefile(f1, f2, /):
    _files.stat(f1), _files.stat(f2)
    return abspath(f1) == abspath(f2)
