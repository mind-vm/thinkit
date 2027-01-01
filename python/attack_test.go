package python_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"runtime/metrics"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mind-vm/thinkit/python"
)

// The scripts of the security review, see docs/sicherheitspruefung.md. The
// first letter says what they are after: c the check and the compiler, n single
// operations that take long, r regular expressions, m memory, s the stack,
// e ways around the limits.
//
// They run in this process, where nothing but gpy itself can stop them.
func TestAttacks(t *testing.T) {
	p := attackPool(t, 4)
	for name, src := range attacks() {
		if name[0] == 'm' {
			continue
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			attack(t, p, src)
		})
	}
}

// What a script really holds must stay near its limit. Garbage comes on top,
// as the collector runs when the heap has doubled.
func TestMemoryAttacks(t *testing.T) {
	p := attackPool(t, 1)
	for name, src := range attacks() {
		if name[0] != 'm' {
			continue
		}
		t.Run(name, func(t *testing.T) {
			runtime.GC() // the script before has raised the size at which it runs
			base := heapInUse()
			var peak atomic.Uint64
			stop, stopped := make(chan struct{}), make(chan struct{})
			go func() {
				defer close(stopped)
				for {
					select {
					case <-stop:
						return
					case <-time.After(time.Millisecond):
						peak.Store(max(peak.Load(), heapInUse()))
					}
				}
			}()
			attack(t, p, src)
			close(stop)
			<-stopped
			if most := base + 8*attackMemory; peak.Load() > most && !raceEnabled {
				t.Errorf("the heap grew to %d MB, from %d MB", peak.Load()>>20, base>>20)
			}
		})
	}
}

const attackMemory = 32 << 20

func heapInUse() uint64 {
	s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/memory/classes/heap/stacks:bytes"}}
	metrics.Read(s)
	return s[0].Value.Uint64() + s[1].Value.Uint64()
}

func attackPool(t *testing.T, n int) *python.Pool {
	return newPool(t, python.PoolConfig{Isolation: python.InProcess, MaxConcurrent: n, Queue: 1000, TenantQueue: 1000})
}

func attack(t *testing.T, p *python.Pool, src string) {
	h := python.NewHost()
	must(t, h.Func("def host(x: object) -> object", func(x any) any { return x }))
	start := time.Now()
	_, err := p.Run(context.Background(), python.Job{Name: "a.py", Source: src, Check: true, RunOptions: python.RunOptions{Host: h,
		Limits: python.Limits{Memory: attackMemory, ExecTime: slower * 400 * time.Millisecond, Steps: python.Unlimited, Timeout: slower * 20 * time.Second}}})
	if d := time.Since(start); d > slower*15*time.Second && !raceEnabled { // the race detector makes it four times slower
		t.Errorf("took %v", d)
	}
	var ie *python.InternalError
	if errors.As(err, &ie) {
		t.Errorf("%v\n%s", ie, ie.Stack)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("only the timeout ended it: %v", err)
	}
}

// The check is work, too: it ends with the context, and with Limits.Timeout.
func TestCheckCanBeCanceled(t *testing.T) {
	both(t, func(t *testing.T, iso python.Isolation) {
		p := newPool(t, python.PoolConfig{Isolation: iso, MaxConcurrent: 1})
		job := python.Job{Source: attacks()["c comps"], Check: true, RunOptions: python.RunOptions{Limits: python.Limits{Timeout: 100 * time.Millisecond}}}
		start := time.Now()
		_, err := p.Run(context.Background(), job)
		var le *python.LimitError
		if !errors.As(err, &le) || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("got %v", err)
		}
		if d := time.Since(start); d > slower*time.Second && !raceEnabled {
			t.Errorf("took %v", d)
		}
		job.Source = "1"
		job.Limits = python.Limits{}
		if _, err := p.Run(context.Background(), job); err != nil {
			t.Errorf("the pool is not usable any more: %v", err)
		}
		s, err := p.Session(context.Background(), "", python.SessionOptions{Limits: python.Limits{Timeout: 100 * time.Millisecond}})
		must(t, err)
		if _, err := s.Run(context.Background(), "a.py", attacks()["c comps"], python.ScriptOptions{Check: true}); !errors.As(err, &le) {
			t.Errorf("session: got %v", err)
		}
		if _, err := s.Run(context.Background(), "a.py", "1", python.ScriptOptions{}); !errors.Is(err, python.ErrSessionLost) {
			t.Errorf("session after a limit: got %v", err)
		}
	})
}

var rep = strings.Repeat

// attacks builds the scripts when they are needed: workers are this program,
// too, and should not start with hundreds of large texts.
var attacks = sync.OnceValue(func() map[string]string {
	all := map[string]string{
		// --- compile time: not under ExecTime ---
		"c parens":        "x=" + rep("(", 100000) + "1" + rep(")", 100000),
		"c unary":         "x=" + rep("-", 200000) + "1",
		"c not":           "x=" + rep("not ", 200000) + "1",
		"c binop chain":   "x=1" + rep("+1", 500000),
		"c and chain":     "x=1" + rep(" and 1", 300000),
		"c attr chain":    "x=a" + rep(".b", 300000),
		"c call chain":    "x=print" + rep("()", 300000),
		"c index chain":   "x=[]" + rep("[0]", 300000),
		"c elif chain":    "x=1\nif x==0: pass\n" + rep("elif x==2: pass\n", 100000),
		"c ternary":       "x=" + rep("1 if 1 else ", 100000) + "1",
		"c compare chain": "x=1" + rep("<1", 300000),
		"c assign chain":  rep("x=", 200000) + "1",
		"c str concat":    "x=" + rep("'a' ", 500000),
		"c lambda":        "x=" + rep("lambda: ", 100000) + "1",
		"c many lines":    rep("x = 1\n", 1000000),
		"c many funcs":    rep("def f(a: int) -> int:\n  return a+1\n", 100000),
		"c fold shift":    "x = 1 << 1000000000000",
		"c fold mul":      "x = 'a' * 100000000000",
		"c fold pow":      "x = 9**9**9",
		"c big list":      "x=[" + rep("1,", 2000000) + "]",
		"c big dict":      "x={" + rep("1:2,", 1000000) + "}",
		"c infer tuple":   "a=(1,'a')\n" + rep("a=(a,a)\n", 60),
		"c infer list":    "a=[1]\n" + rep("a=[a,a]\n", 60),
		"c infer dict":    "a={'k':1}\n" + rep("a={'a':a,'b':a}\n", 60),
		"c infer union":   "a=1\nimport random\n" + rep("if random.random()<2: a=[a]\nelse: a=(a,a)\n", 60),
		"c infer funcs":   "def f0(x): return (x,x)\n" + callChain(200) + "f200(1)",
		"c infer calls":   "def f0(x): return x\n" + callFan(40) + "f40(1)",
		"c huge int":      "x=" + rep("9", 3000000),
		"c huge float":    "x=0." + rep("9", 3000000),
		"c nested fstr":   "x=" + rep("f'{", 50) + "1" + rep("}'", 50),
		"c match alts":    "x=1\nmatch x:\n  case " + rep("1|", 200000) + "1: pass",
		"c decorators":    rep("@print\n", 200000) + "def f(): pass",
		"c nested comp":   "x=[1 " + rep("for i in [1] ", 2000) + "]",
		"c nested if":     nestedIfs(80),
		"c backtrack":     "x=" + rep("[(", 40) + "1" + rep(")]", 40) + " = 2",
		"c backtrack2":    rep("(a,", 40) + "b" + rep(")", 40) + " + 1 = 2",
		"c with paren":    "with " + rep("(", 60) + "a" + rep(")", 60) + " as b, c: pass",
		"c lambda bt":     "x=" + rep("(lambda a=", 60) + "1" + rep(": 1)", 60),
		"c global names":  manyLines("x%d = 1\n", 100000),
		"c branches":      "x=1\n" + manyLines("if x: y%d=1\n", 50000),
		"c loops infer":   "a=b=c=d=0\n" + rep("for i in range(1):\n", 1) + rep(" a,b,c,d=(b,c),(c,d),(d,a),(a,b)\n", 60),
		// --- CPU: a single operation ---
		"n comb":          "import math\nmath.comb(10**6, 5*10**5)",
		"n perm":          "import math\nmath.perm(10**6, 9*10**5)",
		"n factorial":     "import math\nwhile 1: math.factorial(60000)",
		"n isqrt":         "import math\nx=(1<<999000)\nwhile 1: math.isqrt(x)",
		"n gcd":           "import math\na=(1<<999000)-1\nb=(1<<998000)-3\nwhile 1: math.gcd(a,b)",
		"n lcm":           "import math\na=(1<<999000)-1\nb=(1<<998000)-3\nwhile 1: math.lcm(a,b)",
		"n modinv":        "x=pow((1<<990000)-1, -1, (1<<990001)-3)",
		"n pow mod even":  "x=pow(3, (1<<990000)-1, (1<<990001))",
		"n divmod":        "a=(1<<999000)-1\nb=(1<<500000)-3\nwhile 1: divmod(a,b)",
		"n prod":          "import math\nmath.prod(range(1,10**6))",
		"n hex":           "a=(1<<999000)-1\nwhile 1: hex(a)",
		"n fmt b":         "a=(1<<999000)-1\nwhile 1: f'{a:_b}'",
		"n fmt d":         "a=(1<<999000)-1\nf'{a:d}'",
		"n fmt comma":     "a=(1<<999000)-1\nf'{a:,}'",
		"n pct d":         "a=(1<<999000)-1\n'%d' % a",
		"n fmt e":         "f'{1.5:.100000000f}'",
		"n fmt prec":      "'%.*f' % (10**9, 1.5)",
		"n fmt str":       "'{:>{}}'.format('a', 10**10)",
		"n int base":      "int('z'*3000000, 36)",
		"n int hex":       "while 1: int('f'*240000, 16)",
		"n int bytes":     "int.from_bytes(bytes(50000000), 'big')",
		"n to bytes":      "(1).to_bytes(10**11, 'big')",
		"n float str":     "while 1: float('9'*10000000)",
		"n round":         "round(1<<900000, -200000)",
		"n range slice":   "len(range(10**18)[::3])",
		"n range in":      "'a' in range(10**15)",
		"n range idx":     "range(10**15).index('a')",
		"n list eq":       "a=[0]*2000000\nb=[0]*2000000\nwhile 1: a==b",
		"n list insert":   "a=[0]*2000000\nwhile 1:\n  a.insert(0,1); a.pop()",
		"n list del":      "a=[0]*2000000\nwhile 1:\n  a.append(1); del a[0]",
		"n list remove":   "a=[0]*2000000+[1]\nwhile 1:\n  a.remove(1); a.append(1)",
		"n list rev":      "a=[0]*2000000\nwhile 1: a.reverse()",
		"n slice assign":  "a=[0]*1000000\nwhile 1: a[::2]=a[1::2]",
		"n set ops":       "a=set(range(300000))\nwhile 1: a & a | a ^ a",
		"n hash coll":     "d={}\nfor i in range(300000): d[i<<40]=1",
		"n hash coll61":   "d={}\nM=(1<<61)-1\nfor i in range(1,100000): d[i*M]=1",
		"n hash coll flt": "d={}\nfor i in range(1,300000): d[float(i<<45)]=1",
		"n hash tup":      "d={}\nfor i in range(300000): d[(i<<40,0)]=1",
		"n str find":      "s='a'*20000000\nt='a'*10000000+'b'\nwhile 1: s.find(t)",
		"n str rfind":     "s='a'*20000000\nt='b'+'a'*10000000\nwhile 1: s.rfind(t)",
		"n str count":     "s='ab'*10000000\nwhile 1: s.count('ba')",
		"n str in":        "s='a'*20000000\nt='a'*10000000+'b'\nwhile 1: t in s",
		"n str translate": "s='a'*5000000\nwhile 1: s.translate({97:'bb'})",
		"n expandtabs":    "'\\t'.expandtabs(10**10)",
		"n expandtabs2":   "('\\t'*100000).expandtabs(10**5)",
		"n zfill":         "'1'.zfill(10**11)",
		"n center":        "'1'.center(10**11)",
		"n str idx uni":   "s='ä'*10000000\nwhile 1: s[5000000]",
		"n str iter uni":  "s='ä'*10000000\nwhile 1: s[1:-1]",
		"n str normalize": "s='Ä'*5000000\nwhile 1: s.casefold(); s.title(); s.swapcase()",
		"n splitlines":    "s='a\\n'*5000000\nwhile 1: s.splitlines()",
		"n strip chars":   "s='a'*100000\nt=''.join(chr(i) for i in range(1000,100000))+'a'\nwhile 1: s.strip(t)",
		"n sort":          "a=list(range(2000000))\nwhile 1: a.sort(key=lambda x:-x)",
		"n sort str":      "a=['a'*10000+str(i) for i in range(1000)]\nwhile 1: sorted(a)",
		"n sort native":   "a=[(i*7919)%1000003 for i in range(1000000)]\nwhile 1: sorted(a)",
		"n min max":       "a=[0]*2000000\nwhile 1: min(a); max(a); sum(a)",
		"n comb it":       "import itertools\nnext(itertools.combinations(range(1000000), 500000))",
		"n prod it":       "import itertools\nnext(itertools.product([1], repeat=10**9))",
		"n perm it":       "import itertools\nfor x in itertools.permutations(range(1000000)): pass",
		"n islice":        "import itertools\nnext(itertools.islice(itertools.count(), 10**15, None))",
		"n accumulate":    "import itertools\nfor x in itertools.accumulate(itertools.repeat(1<<100000)): pass",
		"n deque rot":     "from collections import deque\nd=deque(range(1000000))\nwhile 1: d.rotate(499999)",
		"n deque idx":     "from collections import deque\nd=deque(range(1000000))\nwhile 1: d.insert(500000,1); d.pop()",
		"n counter":       "from collections import Counter\nwhile 1: Counter('a'*5000000).most_common()",
		"n elements":      "from collections import Counter\nlist(Counter({'a':10**12}).elements())",
		"n rand bits":     "import random\nrandom.getrandbits(10**12)",
		"n rand bytes":    "import random\nrandom.randbytes(10**11)",
		"n rand choices":  "import random\nrandom.choices([1],k=10**11)",
		"n rand sample":   "import random\nrandom.sample(range(10**12),k=10**8)",
		"n shuffle":       "import random\na=[0]*2000000\nwhile 1: random.shuffle(a)",
		"n hashlib":       "import hashlib\nb=b'a'*50000000\nwhile 1: hashlib.sha256(b).hexdigest()",
		"n pbkdf2":        "import hashlib\nhashlib.pbkdf2_hmac('sha256',b'a',b'b',10**10)",
		"n b64":           "import base64\nb=b'a'*20000000\nwhile 1: base64.b64encode(b)",
		"n html":          "import html\ns='<'*5000000\nwhile 1: html.escape(s)",
		"n html un":       "import html\ns='&amp;'*2000000\nwhile 1: html.unescape(s)",
		"n json indent":   "import json\njson.dumps([[1]*1000]*1000, indent=1000000)",
		"n json nest ind": "import json\na=[]\nfor i in range(300): a=[a]\njson.dumps(a, indent=10**7)",
		"n json loads":    "import json\ns='['+'1,'*5000000+'1]'\nwhile 1: json.loads(s)",
		"n json num":      "import json\njson.loads('9'*3000000)",
		"n json str":      "import json\ns=json.dumps('\\\\'*5000000)\nwhile 1: json.loads(s)",
		"n strftime":      "from datetime import datetime\ndatetime(2024,1,1).strftime('%c'*3000000)",
		"n strptime":      "from datetime import datetime\ndatetime.strptime('1'*30000, '%d'*15000)",
		"n textwrap":      "import textwrap\ntextwrap.wrap('a'*5000000, 1)",
		"n textwrap2":     "import textwrap\ntextwrap.indent('a\\n'*3000000,' '*1000)",
		"n fraction":      "from fractions import Fraction\nx=Fraction((1<<900000)-1,(1<<900000)-3)\nwhile 1: x+x",
		"n fraclimit":     "from fractions import Fraction\nFraction((1<<900000)-1,(1<<900000)-3).limit_denominator(10**9)",
		"n fromfloat":     "from fractions import Fraction\nFraction('1e-999999')",
		"n stat":          "import statistics\nstatistics.stdev([1e300,1e-300]*500000)",
		"n heap merge":    "import heapq,itertools\nlist(heapq.merge(itertools.count(),itertools.count()))",
		"n nlargest":      "import heapq\nheapq.nlargest(10**12, range(10**9))",
		"n bisect":        "import bisect\nbisect.bisect(range(10**18), 'a')",
		"n dec add":       "from decimal import *\ngetcontext().prec=MAX_PREC\nDecimal('1e999999999')+1",
		"n dec add2":      "from decimal import *\ngetcontext().prec=10**9\nDecimal('1e99999999')+Decimal('1e-99999999')",
		"n dec exp":       "from decimal import *\ngetcontext().prec=1000000\nDecimal(1).exp()",
		"n dec pow":       "from decimal import *\ngetcontext().prec=300000\nDecimal('1.7')**Decimal('1.3')",
		"n dec powint":    "from decimal import *\ngetcontext().prec=1000000\nDecimal('1.7')**(10**9)",
		"n dec powmod":    "from decimal import *\ngetcontext().prec=100000\npow(Decimal(3),Decimal('9'*90000),Decimal('7'*90000))",
		"n dec div":       "from decimal import *\ngetcontext().prec=10**8\nDecimal(1)/3",
		"n dec sqrt":      "from decimal import *\ngetcontext().prec=1000000\nDecimal(2).sqrt()",
		"n dec hash":      "from decimal import *\nhash(Decimal('1e999999999'))",
		"n dec cmp":       "from decimal import *\nDecimal('1e999999999')==10**1000",
		"n dec cmp flt":   "from decimal import *\nDecimal('1e-999999999')<1.5",
		"n dec quant":     "from decimal import *\ngetcontext().prec=10**9\nDecimal(1).quantize(Decimal('1e-900000000'))",
		"n dec str":       "from decimal import *\nf\"{Decimal('1e999999999'):f}\"",
		"n dec round":     "from decimal import *\nround(Decimal('1e999999'))",
		"n dec mod":       "from decimal import *\ngetcontext().prec=1000000\nDecimal('1e999999')%7",
		"n dec ratio":     "from decimal import *\nDecimal('1e-99999999').as_integer_ratio()",
		"n dec log10":     "from decimal import *\ngetcontext().prec=200000\nDecimal(7).log10()",
		"n dec shift":     "from decimal import *\ngetcontext().prec=10**9\nDecimal(1).shift(9*10**8)",
		"n dec next":      "from decimal import *\ngetcontext().prec=10**9\nDecimal(1).next_plus()",
		"n dec parse":     "from decimal import *\nDecimal('9'*20000000)",
		"n fromint dec":   "from decimal import *\nDecimal((1<<999000)-1)",
		"n struct":        "import struct\nstruct.pack('1000000000x')",
		"n zoneinfo":      "from zoneinfo import ZoneInfo\nfrom datetime import *\nz=ZoneInfo('Europe/Berlin')\nwhile 1: datetime(9999,12,31,tzinfo=z).utcoffset()",
		"n str mul uni":   "x='ä'*10**11",
		"n memrepr":       "a=[0]*3000000\nrepr(a)",
		"n str join gen":  "''.join('a' for _ in iter(int,1))",
		"n enum many":     "from enum import Enum\nE=Enum('E',{'a%d'%i:i for i in range(300000)})\nlist(E)",
		"n mro":           "class A: pass\nfor i in range(100000):\n  class A(A): pass",
		"n mro diamond":   "class A: pass\nclass B: pass\nfor i in range(400):\n  class C(A,B): pass\n  class D(B): pass\n  A,B=C,D",
		"n deep attr":     "class A: pass\nfor i in range(450):\n  class A(A): pass\nx=A()\nwhile 1: hasattr(x,'q')",
		"n getitem step":  "a=[0]*3000000\nwhile 1: a[::-1]",
		"n bytes find":    "a=b'a'*20000000\nb=b'a'*10000000+b'b'\nwhile 1: a.find(b)",
		"n bytes repl":    "a=bytearray(b'a'*1000000)\nwhile 1: a.replace(b'a',b'bb')",
		"n bytes hex":     "a=b'a'*10000000\nwhile 1: a.hex()",
		"n lru":           "import functools\n@functools.lru_cache(maxsize=None)\ndef f(x): return 'a'*100000+str(x)\nfor i in range(10**9): f(i)",
		"n tee":           "import itertools\na,b=itertools.tee(itertools.count())\nfor x in a: pass",
		"n groupby":       "import itertools\nfor k,g in itertools.groupby(itertools.repeat(1)): list(g)",
		"n cycle":         "import itertools\nlist(itertools.cycle([1]))",
		"n template":      "import string\nstring.Template('$a'*1000000).substitute(a='b'*1000)",
		"n fmt nested":    "'{:{}{}}'.format('a','>',10**9)",
		"n csv write":     "import csv,io\nf=io.StringIO()\nw=csv.writer(f)\nwhile 1: w.writerow(['a\"'*1000]*100)",
		"n sniff":         "import csv\ncsv.Sniffer().sniff('a,b;c\\t'*300000)",
		"n deepcopy":      "import copy\na=[[0]*1000 for _ in range(1000)]\nwhile 1: copy.deepcopy(a)",
		"n pathlib":       "from pathlib import Path\nPath('a/'*1000000).parts",
		"n normpath":      "import os\nwhile 1: os.path.normpath('a/../'*1000000)",
		"n fnmatch":       "from pathlib import PurePath\nPurePath('a'*5000).match('*a'*2000+'b')",
		// --- regex ---
		"r backref":    "import re\nre.match(r'(a*)(a*)(a*)(a*)\\1\\2\\3\\4b','a'*300)",
		"r lookahead":  "import re\nre.match(r'(?=(a+)+$)b|(?:(?=a+$)a)*c','a'*50000)",
		"r lookbehind": "import re\nre.search(r'(?<=a{1000})b','a'*200000)",
		"r repeat":     "import re\nre.match(r'(?:a{0,1000}){0,1000}b','a'*2000)",
		"r alt many":   "import re\nre.compile('|'.join(str(i) for i in range(500000)))",
		"r class":      "import re\nre.compile('['+''.join(chr(i) for i in range(1000,60000,2))+']{1,500}')",
		"r sub fn":     "import re\nre.sub('a?','bbbbbbbbbb','a'*3000000)",
		"r split":      "import re\nre.split('','a'*3000000)",
		"r cache":      "import re\ni=0\nwhile 1:\n  re.compile('a{%d}b{500}c'%(i%900)+str(i)); i+=1",
		"r poly":       "import re\nre.search(r'.*.*.*=.*x','='*20000)",
		"r icase":      "import re\nre.search(r'(?i)(\\w+\\s*)+$','aB '*20000+'!')",
		"r stack":      "import re\nre.match(r'(?:(a)|b)*','ab'*2000000)",
		"r neg look":   "import re\nre.search(r'(?:(?!b).)*c','a'*100000)",
		"r verbose":    "import re\nre.compile(' '*10000000, re.X)",
		"r escape":     "import re\ns='.'*5000000\nwhile 1: re.escape(s)",
		// --- memory: held outside of the tracer ---
		"m big garbage":   "while 1: x='a'*60000000",
		"m big garbage l": "while 1:\n  x=None\n  x=[0]*2500000",
		"m list garbage":  "while 1: x=list(range(1000000))",
		"m small slices":  "l=[]\nwhile 1:\n  s=('ab'*500000); l.append(s[7:9])",
		"m split slices":  "l=[]\nwhile 1:\n  s=('ab '*200000); l.append(s.split(' ',1)[0])",
		"m strip slices":  "l=[]\nwhile 1:\n  s=(' '*500000+'ab'); l.append(s.strip())",
		"m partition":     "l=[]\nwhile 1:\n  s=('ab:'+'x'*500000); l.append(s.partition(':')[0])",
		"m removeprefix":  "l=[]\nwhile 1:\n  s=('x'*500000+'ab'); l.append(s.removeprefix('x'*500000))",
		"m regex group":   "import re\nl=[]\nwhile 1:\n  s=('ab:'+'x'*500000); l.append(re.match('ab',s).group())",
		"m regex findall": "import re\nl=[]\nwhile 1:\n  s=('ab:'+'x'*500000); l.append(re.findall('ab',s))",
		"m regex split":   "import re\nl=[]\nwhile 1:\n  s=('ab:'+'x'*500000); l.append(re.split(':',s)[0])",
		"m regex match":   "import re\nl=[]\nwhile 1:\n  s=('ab:'+'x'*500000); l.append(re.match('ab',s))",
		"m json slices":   "import json\nl=[]\nwhile 1:\n  s=('[\"ab\",\"'+'x'*500000+'\"]'); l.append(json.loads(s)[0])",
		"m csv slices":    "import csv\nl=[]\nwhile 1:\n  s=('ab,'+'x'*100000); l.append(next(csv.reader([s]))[0])",
		"m splitlines":    "l=[]\nwhile 1:\n  s=('ab\\n'+'x'*500000); l.append(s.splitlines()[0])",
		"m iter char":     "l=[]\nwhile 1:\n  s='äb'+'x'*500000; l.append(next(iter(s)))",
		"m index char":    "l=[]\nwhile 1:\n  s='äb'+'x'*500000; l.append(s[0])",
		"m unicode slice": "l=[]\nwhile 1:\n  s='äb'+'x'*500000; l.append(s[0:2])",
		"m list slice":    "l=[]\nwhile 1:\n  s=[0]*50000; l.append(s[0:2])",
		"m list pop":      "l=[]\nwhile 1:\n  s=[0]*50000\n  del s[2:]\n  l.append(s)",
		"m list clear":    "l=[]\nwhile 1:\n  s=[0]*50000\n  s.clear()\n  l.append(s)",
		"m dict clear":    "l=[]\nwhile 1:\n  s=dict.fromkeys(range(5000))\n  s.clear()\n  l.append(s)",
		"m dict pop":      "l=[]\nwhile 1:\n  s=dict.fromkeys(range(5000))\n  for k in range(5000): del s[k]\n  l.append(s)",
		"m set pop":       "l=[]\nwhile 1:\n  s=set(range(5000))\n  while s: s.pop()\n  l.append(s)",
		"m deque pop":     "from collections import deque\nl=[]\nwhile 1:\n  s=deque(range(50000))\n  while s: s.popleft()\n  l.append(s)",
		"m bytes slice":   "l=[]\nwhile 1:\n  s=b'ab'*500000; l.append(s[0:2])",
		"m bytearray":     "l=[]\nwhile 1:\n  s=bytearray(500000); del s[2:]; l.append(s)",
		"m bytesio":       "import io\nl=[]\nwhile 1:\n  f=io.BytesIO(); f.write(b'a'*500000); f.seek(0); f.truncate(); l.append(f)",
		"m stringio":      "import io\nl=[]\nwhile 1:\n  f=io.StringIO(); f.write('a'*500000); f.seek(0); f.truncate(); l.append(f)",
		"m stringio line": "import io\nl=[]\nwhile 1:\n  f=io.StringIO('ab\\n'+'a'*500000); l.append(f.readline())",
		"m bigint shift":  "l=[]\nwhile 1:\n  x=1<<900000; l.append(x>>899900)",
		"m bigint and":    "l=[]\nM=(1<<900000)-1\nwhile 1: l.append(M & (1<<100))",
		"m bigint mod":    "l=[]\nM=(1<<900000)-1\nwhile 1: l.append(M % (1<<100))",
		"m bigint sub":    "l=[]\nM=(1<<900000)+(1<<100)\nN=1<<900000\nwhile 1: l.append(M-N)",
		"m bigint div":    "l=[]\nM=(1<<900000)-1\nN=1<<899900\nwhile 1: l.append(M//N)",
		"m dec small":     "from decimal import *\ngetcontext().prec=100000\nl=[]\na=Decimal(1)/3\nwhile 1: l.append(a-a+1)",
		"m exceptions tb": "l=[]\ndef f(n):\n  if n: f(n-1)\n  else: raise ValueError\nwhile 1:\n  try: f(400)\n  except ValueError as e: l.append(e)",
		"m partial kw":    "import functools\nl=[]\nwhile 1: l.append(functools.partial(print, **{'a%d'%i:i for i in range(500)}))",
		"m re compiled":   "import re\nl=[]\ni=0\nwhile 1:\n  l.append(re.compile('a{900}b{900}%d'%i)); i+=1",
		"m re compiled c": "import re\nl=[]\ni=0\nc='['+''.join(chr(j) for j in range(1000,20000,2))+']'\nwhile 1:\n  l.append(re.compile(c+str(i))); i+=1",
		"m gens":          "l=[]\ndef g(*a):\n  yield\nwhile 1:\n  x=g(*range(1000)); next(x); l.append(x)",
		"m interned":      "class A: pass\na=A()\ni=0\nwhile 1:\n  setattr(a,'x'*1000+str(i),i); delattr(a,'x'*1000+str(i)); i+=1",
		"m shapes":        "class A: pass\ni=0\nwhile 1:\n  a=A(); setattr(a,'x%d'%i,i); i+=1",
		"m enums":         "from enum import Enum\nl=[]\ni=0\nwhile 1:\n  l.append(Enum('E%d'%i,['a%d'%j for j in range(100)])); i+=1",
		"m namedtuples":   "from collections import namedtuple\nl=[]\ni=0\nwhile 1:\n  l.append(namedtuple('E%d'%i,['a%d'%j for j in range(100)])); i+=1",
		"m dataclasses":   "from dataclasses import make_dataclass\nl=[]\nwhile 1: l.append(make_dataclass('E',['a%d'%j for j in range(100)]))",
		"m typevars":      "from typing import *\nl=[]\ni=0\nwhile 1: l.append(TypeVar('T'*1000+str(i))); i+=1",
		"m generic alias": "l=[]\nwhile 1: l.append(tuple[(int,)*1000])",
		"m sort key":      "a=[0]*2000000\nsorted(a,key=lambda x:'a'*1000+str(x))",
		"m groupdict":     "import itertools\nl=[]\nwhile 1: l.append(itertools.product(range(1000),repeat=3))",
		"m combos":        "import itertools\nl=[]\nwhile 1: l.append(itertools.combinations(range(1000),500))",
		"m tee buffer":    "import itertools\na,b=itertools.tee(('x'*1000+str(i) for i in range(10**9)))\nfor x in a: pass",
		"m zoneinfo":      "from zoneinfo import ZoneInfo\nl=[]\nwhile 1: l.append(ZoneInfo('Europe/Berlin'))",
		"m templates":     "import string\nl=[]\nwhile 1: l.append(string.Template('a'*1000))",
		"m random":        "import random\nl=[]\nwhile 1: l.append(random.Random(1))",
		"m contexts":      "from decimal import *\nl=[]\nwhile 1: l.append(Context(prec=5))",
		"m hashes":        "import hashlib\nl=[]\nwhile 1: l.append(hashlib.sha512(b'a'))",
		"m methodcache":   "l=[]\nwhile 1: l.append(type('A',(),{'a%d'%i:i for i in range(100)}))",
		"m host args":     "x='a'*7000000\nfor i in range(900): host(x)",
		"m host list":     "x=[1]*500000\nfor i in range(900): host(x)",
		"m host nest":     "x=[{'a':1}]*200000\nfor i in range(900): host(x)",
		"m print small":   "while 1: print('a')",
		"m exc msg":       "raise ValueError('x'*50000000)",
		"m exc repr":      "raise KeyError(['x'*1000]*50000)",
		"m result":        "'x'*8000000",
		"m result obj":    "class A:\n  def __repr__(s): return 'x'*7000000\n[A()]",
		"m docstring":     "def f(): pass\ni=0\nl=[]\nwhile 1:\n  def f(): pass\n  f.__doc__='a'*10000+str(i); f.x='b'*10000+str(i); i+=1; l.append(f)",
		"m warnings":      manyLines("x%d.foo\n", 20000),
		// --- stack ---
		"s nested call":  "def f(n): return sorted([1],key=lambda x:f(n+1))\nf(0)",
		"s getattr":      "class A:\n  def __getattribute__(s,n): return s.x\nA().y",
		"s repr mix":     "class A:\n  def __repr__(s): return str([A()])\nrepr(A())",
		"s format":       "class A:\n  def __format__(s,f): return f'{A()}'\nf'{A()}'",
		"s hash":         "class A:\n  def __hash__(s): return hash((A(),))\nhash(A())",
		"s iter":         "class A:\n  def __iter__(s): return iter(list(A()))\nlist(A())",
		"s bool":         "class A:\n  def __bool__(s): return not A()\nbool(A())",
		"s add":          "class A:\n  def __add__(s,o): return sum([A(),A()])\nA()+A()",
		"s re.sub":       "import re\ndef f(m): return re.sub('a',f,'a')\nre.sub('a',f,'a')",
		"s json default": "import json\ndef f(o): return json.loads(json.dumps(object(),default=f))\njson.dumps(object(),default=f)",
		"s json hook":    "import json\ndef f(o): return json.loads('{}',object_hook=f)\njson.loads('{}',object_hook=f)",
		"s init_sub":     "class A:\n  def __init_subclass__(c):\n    class B(A): pass\nclass C(A): pass",
		"s with":         "class A:\n  def __enter__(s):\n    with A(): pass\n  def __exit__(s,*a): pass\nwith A(): pass",
		"s del":          "class A:\n  def __del__(s): A()\nfor i in range(100): A()",
		"s exc ctx":      "e=None\nfor i in range(200000):\n  x=ValueError(); x.__context__=e; x.__cause__=e; e=x\nraise e",
		"s exc group":    "e=ValueError()\nfor i in range(100000): e=ExceptionGroup('a',[e])\nraise e",
		"s deep vars":    "a=[]\nfor i in range(1000000): a=[a]\na",
		"s deep tuple":   "a=()\nfor i in range(1000000): a=(a,)\na<a",
		"s deep dict":    "a={}\nfor i in range(1000000): a={'a':a}\na",
		"s partial":      "import functools\nf=int\nfor i in range(390): f=functools.partial(f)\nf()",
		"s property":     "class A:\n  @property\n  def x(s): return s.x\nA().x",
		"s chainmap":     "from collections import ChainMap\nc=ChainMap()\nfor i in range(100000): c=ChainMap(c)\nc.get('a')",
		"s userdict":     "from collections import defaultdict\ndef f(): return d[object()]\nd=defaultdict(f)\nd[1]",
		"s cmp_to_key":   "import functools\ndef c(a,b): return -1 if sorted([1,2],key=functools.cmp_to_key(c)) else 1\nsorted([1,2],key=functools.cmp_to_key(c))",
		"s total_order":  "import functools\n@functools.total_ordering\nclass A:\n  def __lt__(s,o): return s>=o\nA()<A()",
		"s descriptor":   "class D:\n  def __get__(s,o,t): return o.x\nclass A: x=D()\nA().x",
		// --- escaping the limits ---
		"e catch all":     "while 1:\n  try:\n    x='a'*10**9\n  except BaseException as e: pass",
		"e finally":       "def g():\n  try:\n    while 1: pass\n  finally:\n    while 1: pass\ng()",
		"e exit loop":     "class A:\n  def __exit__(s,*a): return True\n  def __enter__(s): pass\nwhile 1:\n  with A():\n    while 1: pass",
		"e gen close":     "def g():\n  while 1:\n    try: yield\n    except GeneratorExit: pass\nx=g(); next(x); x.close()",
		"e sleep":         "import time\ntime.sleep(10**9)",
		"e atexit":        "import atexit",
		"e signal":        "import signal",
		"e host catch":    "while 1:\n  try: host(1)\n  except BaseException: pass",
		"e recursion set": "import sys\nsys.setrecursionlimit(10**9)\ndef f(n): return f(n+1)\nf(0)",
		"e int digits":    "import sys\nsys.set_int_max_str_digits(0)\nstr(1<<999000)",
	}
	moreAttacks(all)
	return all
})

func manyLines(f string, n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, f, i)
	}
	return b.String()
}
func callChain(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "def f%d(x): return f%d((x,x))\n", i, i-1)
	}
	return b.String()
}
func callFan(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "def f%d(x): return (f%d(x),f%d([x]))\n", i, i-1, i-1)
	}
	return b.String()
}
func nestedIfs(n int) string {
	var b strings.Builder
	for i := range n {
		b.WriteString(strings.Repeat(" ", i) + "if 1:\n")
	}
	b.WriteString(strings.Repeat(" ", n) + "pass\n")
	return b.String()
}

func diamonds(n int, head, body string) string {
	var b strings.Builder
	b.WriteString(head)
	fmt.Fprintf(&b, "class A0%s\nclass B0%s\n", body, body)
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "class A%d(A%d, B%d)%s\nclass B%d(A%d, B%d)%s\n", i, i-1, i-1, body, i, i-1, i-1, body)
	}
	return b.String()
}

func moreAttacks(all map[string]string) {
	big := "(" + rep("(1,'a'),", 20) + ")"
	for n, s := range map[string]string{
		"c diamond find":   diamonds(60, "", ": pass") + "A60().x\n",
		"c diamond sub":    diamonds(60, "", ": pass") + "def f(x: int) -> None: pass\nclass Z: pass\ndef g(x: Z) -> None: pass\ng(A60())\n",
		"c diamond names":  diamonds(60, "", ": pass") + "a = A60()\nprint(a.y)\nprint(a.z)\n",
		"c diamond data":   diamonds(60, "from dataclasses import dataclass\n", ":\n  x: int = 1\n  y: int = 2"),
		"c diamond deco":   strings.ReplaceAll(diamonds(60, "from dataclasses import dataclass\n", ":\n  x: int = 1"), "class ", "@dataclass\nclass ") + "A60(1)\n",
		"c class chain":    "class A0: pass\n" + classChain(20000) + "A20000().x\n",
		"c big types":      "a = " + big + "\nb = " + big + "\n" + rep("if a: a = b\nelse: a = "+big+"\n", 5000),
		"c big calls":      "def f(x: tuple[" + rep("tuple[int,str],", 45) + "int]): pass\na = " + big + "\n" + rep("f(a)\n", 100000),
		"c union calls":    "def f(x: " + rep("list[dict[str,int]|set[int]]|", 5) + "int): pass\na = [{1:2}]\n" + rep("f(a)\n", 100000),
		"c many elts":      "a = [" + manyLines("(%d,'a',[1]),", 60000) + "]",
		"c distinct elts":  "a = [" + manyLines("(1,)*%d,", 50000) + "]\n",
		"c distinct types": "a = [" + distinctTuples(3000) + "]\n",
		"c long tuple":     "a = (" + rep("1,", 200000) + ")\n" + rep("b = a\nif b: a = (b, b)\n", 1000),
		"c str annot":      "x: '" + rep("list[", 80) + "int" + rep("]", 80) + "'\n" + rep("y: 'dict[str, list[int]]' = {}\n", 20000),
		"c many bodies":    manyLines("x%d = 1\n", 15000) + manyLines("def f%d(): x1\n", 15000),
		"c lambdas":        manyLines("x%d = 1\n", 15000) + rep("lambda: x1\n", 15000),
		"c comps":          manyLines("x%d = 1\n", 15000) + rep("[x1 for i in [1]]\n", 15000),
		"c bad attrs":      "class A: pass\n" + manyLines("A.x%d = 1\n", 10000) + "a = A()\n" + rep("a.q\n", 20000),
		"c nested loops":   nestedLoops(60),
		"c try nest":       nestedTries(40),
		"c attr joins":     "class A:\n  def __init__(s): s.x = 1\n" + rep("a = A(); a.x = (a.x, a.x)\n", 5000),
		"c dict widen":     "d = {}\n" + rep("d[1] = d\nd[(1, d)] = (d, d)\n", 5000),
		"c list widen":     "l = []\n" + rep("l.append((l, l))\n", 20000),
		"c walrus":         "a = 1\n" + rep("(a := (a, a))\n", 10000),
		"c zip nest":       "a = [1]\n" + rep("a = list(zip(a, a, a))\n", 5000),
		"c swap":           "a, b = 1, 2\n" + rep("a, b = b, (a, b)\n", 10000),
		"m lineterminator": "import csv, io\nl=[]\ni=0\nwhile 1:\n  l.append(csv.writer(io.StringIO(), lineterminator='a'*10000+str(i))); i+=1",
		"m timezone names": "from datetime import *\nl=[]\ni=0\nwhile 1:\n  l.append(timezone(timedelta(hours=1), 'a'*10000+str(i))); i+=1",
		"m property docs":  "l=[]\ni=0\nwhile 1:\n  l.append(property(None,None,None,'a'*10000+str(i))); i+=1",
		"m newtypes":       "from typing import NewType\nl=[]\ni=0\nwhile 1:\n  l.append(NewType('a'*10000+str(i), int)); i+=1",
		"m products":       "import itertools\nl=[]\nwhile 1: l.append(itertools.product([1,2], repeat=5000))",
		"m class names":    "l=[]\ni=0\nwhile 1:\n  l.append(type('a'*10000+str(i),(),{})); i+=1",
		"m class chain":    "class A: pass\nwhile 1:\n  class A(A): pass",
		"m supers":         "l=[]\nwhile 1:\n  class A: pass\n  l.append(super(A, A()))",
		"m tracebacks":     "l=[]\ndef f(n):\n  if n: f(n-1)\n  raise ValueError\nwhile 1:\n  try: f(60)\n  except ValueError as e: l.append(e)",
		"m kw names":       "import functools\nl=[]\ni=0\nwhile 1:\n  l.append(functools.partial(print, **{'k'*10000+str(i): 1})); i+=1",
		"m re keys":        "import re\ni=0\nwhile 1:\n  re.compile('(?x)a' + ' '*1000000 + str(i)); i+=1",
	} {
		all[n] = s
	}
}

func classChain(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "class A%d(A%d): pass\n", i, i-1)
	}
	return b.String()
}
func distinctTuples(n int) string {
	var b strings.Builder
	k := []string{"1", "'a'", "1.5", "None", "b'a'"}
	for i := range n {
		b.WriteString("(")
		for j := i; j > 0; j /= 5 {
			b.WriteString(k[j%5] + ",")
		}
		b.WriteString("),")
	}
	return b.String()
}
func nestedLoops(n int) string {
	var b strings.Builder
	b.WriteString("a=b=c=d=0\n")
	for i := range n {
		b.WriteString(strings.Repeat(" ", i) + "for i in range(1):\n")
	}
	b.WriteString(strings.Repeat(strings.Repeat(" ", n)+"a,b,c,d=(b,c),(c,d),(d,a),(a,b)\n", 500))
	return b.String()
}
func nestedTries(n int) string {
	var b strings.Builder
	b.WriteString("a=1\n")
	for i := range n {
		b.WriteString(strings.Repeat(" ", i) + "try:\n")
	}
	b.WriteString(strings.Repeat(" ", n) + "a=(a,a)\n")
	for i := n - 1; i >= 0; i-- {
		p := strings.Repeat(" ", i)
		b.WriteString(p + "except ValueError:\n" + p + " a=(a,a)\n" + p + "finally:\n" + p + " a=[a]\n")
	}
	return b.String()
}
