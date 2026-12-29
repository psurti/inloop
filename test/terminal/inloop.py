"""Runs inloop-debug in a simulated terminal, with its own home folder."""
import os,pty,sys,time,select,fcntl,termios,struct,codecs,tempfile
from vt import VT
S=tempfile.mkdtemp(); INLOOP=os.path.join(os.path.dirname(os.path.abspath(__file__)),'..','..','inloop-debug')
class Z:
    def __init__(s,repo,w=120,h=30,apple=True,env={},exe=INLOOP,args=()):
        s.d=tempfile.mktemp(dir=S); s.vt=VT(w,h,apple); s.dec=codecs.getincrementaldecoder('utf8')('replace'); s.raw=b''; s.st=None
        s.pid,s.fd=pty.fork()
        if s.pid==0:
            time.sleep(.12); os.chdir(repo)
            e=dict(os.environ); e.pop('NO_COLOR',None); e.update(HOME=S+'/home',TERM='xterm-256color',COLORTERM='truecolor',TERM_PROGRAM='Apple_Terminal' if apple else 'iTerm.app',INLOOP_DUMP=s.d,INLOOP_TIMES=s.d+'.t'); e.update(env)
            e={k:v for k,v in e.items() if v is not None}
            os.execve(exe,['inloop',*args],e)
        s.size(w,h)
    def size(s,w,h): fcntl.ioctl(s.fd,termios.TIOCSWINSZ,struct.pack('HHHH',h,w,0,0))
    def resize(s,w,h): s.vt.resize(w,h); s.size(w,h)
    def read(s,t):
        end=time.time()+t
        while (left:=end-time.time())>0:
            if not select.select([s.fd],[],[],min(.012,left))[0]: s.vt.feed('',True); continue
            try: b=os.read(s.fd,1<<20)
            except OSError: return False
            if not b: return False
            s.raw+=b; s.vt.feed(s.dec.decode(b))
            for r in s.vt.rep: os.write(s.fd,r.encode())
            s.vt.rep=[]
        return True
    def dump(s):
        try: t=open(s.d).read().split('\n')
        except FileNotFoundError: return None,False,[]
        return t[0].split()[0],t[0].endswith('true'),t[1:-1]
    def ready(s,limit=60):
        e=time.time()+limit
        while time.time()<e:
            s.read(.06)
            if s.dump()[1]: s.read(.08); return True
        return False
    def cursor(s):
        try: x,y=map(int,open(s.d+'.cur').read().split())
        except (FileNotFoundError,ValueError): return None
        got=(s.vt.x,s.vt.y) if s.vt.cur_vis else (-1,0)
        return None if got==((x,y) if x>=0 else (-1,0)) else ('cursor',(x,y),got)
    def check(s):
        for _ in range(12):
            s.read(.04); want=s.dump()[2]; got=s.vt.rows(); bad=[i for i in range(len(want)) if i>=len(got) or want[i]!=got[i]]
            cur=s.cursor()
            if not bad and not cur: return []
        return [(i,want[i],got[i] if i<len(got) else None) for i in bad]+[cur]*bool(cur)
    def key(s,k,t=.12): os.write(s.fd,k.encode()); s.read(t)
    def show(s,title=''): s.check(); print('=== '+title); print('\n'.join(s.vt.rows()))
    def row(s,x): return next((i for i,r in enumerate(s.vt.rows()) if x in r),-1)
    def click(s,x,y,t=.15): s.key(f'\x1b[<0;{x+1};{y+1}M\x1b[<0;{x+1};{y+1}m',t)
    def end(s,limit=3):
        t=time.time()
        while time.time()-t<limit:
            s.read(.04); p,st=os.waitpid(s.pid,os.WNOHANG)
            if p: s.read(.05); os.close(s.fd); return os.waitstatus_to_exitcode(st)
        os.kill(s.pid,9); os.waitpid(s.pid,0); os.close(s.fd); return 'STUCK'
