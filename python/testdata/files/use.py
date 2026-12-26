import csv, io, json, os, os.path
import pathlib
from pathlib import Path, PurePosixPath


def tell(f, *a, **kw):
    try:
        r = f(*a, **kw)
    except Exception as e:
        print('  !', type(e).__name__, str(e).replace('[Errno 66]', '[Errno 39]').replace('[Errno 1] Operation not permitted', '[Errno 21] Is a directory'))
    else:
        print('  ', repr(r))


print('paths')
for p in ['', '.', '/', '//', '///a//b/', 'a', 'a/', './a/./b', 'a/../b', '../x', '/a/b.tar.gz', '.bashrc', 'a.', 'a/.b.c', '..', 'a/b/..', 'x//y']:
    print(repr(p), os.path.split(p), os.path.splitext(p), os.path.basename(p), os.path.dirname(p), os.path.normpath(p), os.path.isabs(p))
    q = PurePosixPath(p)
    print('  ', q, q.parts, repr(q.name), repr(q.stem), repr(q.suffix), q.suffixes, q.parent, [str(x) for x in q.parents], q.root, q.is_absolute())
for a in [('a', 'b'), ('a/', 'b'), ('a', '/b'), ('', 'b'), ('a', ''), ('a', 'b', '..', 'c')]:
    print(os.path.join(*a), Path(*a), PurePosixPath(a[0]).joinpath(*a[1:]))
for a, b in [('a/b', 'a'), ('a', 'a/b'), ('a/b/c', 'a/x'), ('/a/b', '/a'), ('/a', '/'), ('a', 'a')]:
    print(os.path.relpath(a, b), os.path.commonpath([a, b]), os.path.commonprefix([a, b]), PurePosixPath(a).is_relative_to(b))
    tell(PurePosixPath(a).relative_to, b)
    tell(PurePosixPath(a).relative_to, b, walk_up=True)
p = Path('src/main.go')
print(p / 'x', 'root' / p, p.with_name('y.py'), p.with_stem('z'), p.with_suffix('.txt'), p.with_suffix(''), p.as_posix(), repr(p), f'{p}', os.fspath(p))
tell(p.with_suffix, 'txt')
tell(p.with_name, 'a/b')
tell(Path('.').with_name, 'x')
print(p == Path('src') / 'main.go', p == 'src/main.go', len({p, Path('src/main.go')}), sorted([Path('b'), Path('a/c'), Path('a')]), Path('a') < Path('b'))
for pat in ['*.go', 'main.*', 'src/*.go', '*.py', '/src/*.go', 'm??n.go', '[a-m]ain.go', '[!a-m]ain.go', '**/*.go']:
    print(pat, p.match(pat), p.full_match(pat))
print(isinstance(p, os.PathLike), isinstance(p, PurePosixPath), pathlib.PurePath('a'))
tell(lambda: p / 3)
tell(os.path.join, 'a', 3)

print('files')
Path('a.txt').write_text('one\ntwo\nthree\n')
print(open('a.txt').read(), os.path.getsize('a.txt'), os.listdir('.'), os.path.exists('a.txt'), os.path.isfile('a.txt'), os.path.isdir('a.txt'))
with open('a.txt') as f:
    print(f.readline(), f.readlines(), f.closed, f.name, f.mode)
print(f.closed)
tell(f.read)
for line in open('a.txt'):
    print(line, end='')
with open('a.txt', 'a') as f:
    print(f.write('four\n'), f.tell())
    tell(f.read)
with open('a.txt', 'r+') as f:
    f.write('ONE')
    f.seek(0)
    print(f.read())
with open('a.txt') as f:
    tell(f.write, 'x')
open('b.txt', 'w').write('not closed')
print(open('b.txt').read())
with open('b.txt', 'w') as f:
    print('printed', 1, file=f)
    f.writelines(['x\n', 'y\n'])
print(Path('b.txt').read_text().splitlines())
tell(open, 'b.txt', 'x')
tell(open, 'none.txt')
tell(open, 'none/x.txt', 'w')
tell(open, 'b.txt', 'q')
tell(open, 'b.txt', 'rw')
tell(open, 'b.txt', 'rb', encoding='utf-8')
open('empty', 'w').close()
print(repr(Path('empty').read_text()))
with open('bin', 'wb') as f:
    f.write(b'\x00\xff\r\n')
    tell(f.write, 'text')
print(open('bin', 'rb').read(), Path('bin').read_bytes())
tell(Path('bin').read_text)
Path('crlf').write_bytes(b'a\r\nb\rc')
print(repr(Path('crlf').read_text()), repr(open('crlf', newline='').read()))
with open('crlf', 'w', newline='\r\n') as f:
    f.write('1\n2\n')
print(Path('crlf').read_bytes())
Path('uml').write_text('größe', encoding='latin-1')
print(Path('uml').read_bytes(), Path('uml').read_text(encoding='latin-1'))
with open('d.json', 'w') as f:
    json.dump({'a': [1, 2]}, f)
print(json.load(open('d.json')), json.loads(Path('d.json').read_text()))
with open('t.csv', 'w', newline='') as f:
    w = csv.writer(f)
    w.writerow(['n', 'v'])
    w.writerow(['a,b', 1])
print(list(csv.DictReader(open('t.csv', newline=''))))

print('directories')
tell(os.mkdir, 'd')
tell(os.mkdir, 'd')
tell(os.mkdir, 'x/y')
tell(os.makedirs, 'x/y/z')
tell(os.makedirs, 'x/y/z')
tell(os.makedirs, 'x/y/z', exist_ok=True)
Path('p/q').mkdir(parents=True)
Path('p/q').mkdir(parents=True, exist_ok=True)
tell(Path('p/q').mkdir)
tell(Path('a.txt').mkdir, exist_ok=True)
(Path('p') / 'q' / 'f.py').write_text('1')
Path('p/g.py').touch()
Path('p/.h').touch()
tell(os.rmdir, 'p')
tell(os.rmdir, 'a.txt')
tell(os.listdir, 'a.txt')
tell(os.listdir, 'none')
tell(open, 'p')
tell(Path('p').write_text, 'x')
tell(os.stat, 'a.txt/x')
print(sorted(os.listdir('p')), sorted(Path('p').iterdir()), sorted(e.name for e in os.scandir('p') if e.is_file()))
print(sorted((r, sorted(d), sorted(f)) for r, d, f in os.walk('p')))
print([(str(r), sorted(d), sorted(f)) for r, d, f in Path('p').walk()])
for pat in ['*', '*.py', '**/*.py', '**/*', '**', '*/', 'q/*', '**/', '?.py', 'none/*', '**/q']:
    print(pat, sorted(str(x) for x in Path('p').glob(pat)))
print(sorted(str(x) for x in Path('.').rglob('*.py')), sorted(str(x) for x in Path().glob('*.txt')))
tell(lambda: list(Path('p').glob('')))

print('moving')
os.rename('a.txt', 'p/a2.txt')
print(os.path.exists('a.txt'), Path('p/a2.txt').read_text()[:3])
print(repr(Path('p/a2.txt').rename('p/a3.txt')))
Path('p/a3.txt').replace(Path('b.txt'))
print(open('b.txt').readline())
os.rename('p/q', 'x/moved')
print(os.listdir('x/moved'))
tell(os.rename, 'none', 'y')
tell(os.rename, 'b.txt', 'none/y')
os.remove('b.txt')
tell(os.remove, 'b.txt')
Path('b.txt').unlink(missing_ok=True)
tell(Path('b.txt').unlink)
os.remove(Path('x/moved/f.py'))
os.rmdir('x/moved')
tell(os.removedirs, 'x/y/z')
print(os.path.exists('x'))
cwd = os.getcwd()
print(os.path.isabs(cwd), Path.cwd() == Path(cwd), Path('bin').resolve() == Path(cwd, 'bin'), os.path.abspath('bin') == os.path.join(cwd, 'bin'), Path(cwd, 'bin').exists())
print(os.stat('bin').st_size, Path('bin').stat().st_size, os.path.samefile('bin', './p/../bin'))
try:
    open('none')
except OSError as e:
    print(e.errno, e.strerror, e.filename, e.args)
print(OSError(1, 'm'), OSError('x'), repr(FileNotFoundError(2, 'No', 'f')))
