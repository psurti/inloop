"""Checks where pictures are in a simulated iTerm2, on the Markdown files of repositories.
usage: go build -tags inloopdebug -o inloop-debug . && python3 test/terminal/pictures.py [REPOSITORY...]
Without a repository it makes one.
"""
import base64,random,subprocess,sys
import vt as V
from inloop import *
class PT(V.VT):
    """Knows which cell shows which part of which picture."""
    def __init__(s,*a): super().__init__(*a); s.kit={}; s.data={}
    def esc(s,k,m):
        if not k.startswith('\x1b_G'): return super().esc(k,m)
        head,_,data=k[3:-2].partition(';'); a=dict(p.split('=',1) for p in head.split(',') if p); act=a.get('a')
        assert a['q']=='2', 'the terminal would answer'
        if act=='d':
            s.kit={}
            if a['d']=='A': s.data={}
        elif act=='p':
            assert int(a['i']) in s.data, 'the picture was not sent'
            s.kit[a['i'],a['p']]=(s.y,s.x,a)
        else:
            if 'i' in a: s.now=int(a['i']); s.data[s.now]=''
            s.data[s.now]+=data
            if a['m']=='0': assert base64.b64decode(s.data[s.now])[:4]==b'\x89PNG'
    def shown(s):
        out={}
        for y,x,a in s.kit.values():
            w,h=int(a['c']),int(a['r']); cw,ch=int(a['w'])//w,int(a['h'])//h
            for j in range(h):
                for i in range(w): out[y+j,x+i]=(int(a['i']),int(a['x'])//cw+i,int(a['y'])//ch+j)
        return out
import inloop as M
M.VT=PT
class ZP(Z):
    def __init__(s,*a): super().__init__(*a,env={'TERM_PROGRAM_VERSION':'3.7.10','TMUX':''})
    def size(s,w,h): fcntl.ioctl(s.fd,termios.TIOCSWINSZ,struct.pack('HHHH',h,w,w*8,h*17))
    def want(s):
        out={}
        for l in open(s.d+'.pic').read().split('\n'):
            if l:
                i,px,py,w,h,x,y=map(int,l.split())
                for b in range(h):
                    for a in range(w): out[y+b,x+a]=(i,px+a,py+b)
        return out
    def same(s):
        for _ in range(25):
            s.read(.04)
            if s.want()==s.vt.shown(): return True
        return False
def sample():
    """A repository with new Markdown files that have diagrams."""
    d=os.path.join(S,'sample'); os.mkdir(d); subprocess.run(['git','init','-q',d],check=True)
    flow='```mermaid\nflowchart TD\n  A[Start] --> B{Ready?}\n  B -->|yes| C[Go]\n  B -->|no| A\n  C --> D[End]\n```\n'
    seq='```mermaid\nsequenceDiagram\n  User->>inloop: Press v\n  inloop->>Copy: Draw\n  Copy-->>inloop: Picture\n```\n'
    wide='```mermaid\nflowchart LR\n'+''.join(f'  a{i}[Station number {i}] --> a{i+1}[Station number {i+1}]\n' for i in range(12))+'```\n'
    text='```mermaid\nflowchart LR\n  A[\u65e5\u672c] --> B[ok]\n```\n'
    for n,b in (('a.md',(flow,seq)),('b.md',(wide,text,flow)),('c.md',(seq,seq))):
        with open(os.path.join(d,n),'w') as f: f.write('# '+n+'\n\nA flowchart.\n\n'+'\nMore text here.\n\n'.join(b)+'\nThe end.\n')
    with open(os.path.join(d,'z.txt'),'w') as f: f.write('plain\n'*40)
    for n in os.listdir(d): os.utime(os.path.join(d,n),(1e9,1e9)) # the newest comes first, and a diagram must be at the top
    return d
if __name__=='__main__':
    random.seed(3); tot=bad=seen=0
    keys=['\x0e']*6+['\x10']*4+['\x16','\x1b[5~','n','p',']',']','[','f','s','b','\r','\x1b[<65;60;10M','\x1b[<64;60;10M','/a\r','/flow','\x07','?','2','1','}','{','t','T','T','\x1b>','\x1b<','v','v','v','r']
    sizes=((120,30),(200,50),(90,24)); mine=sample()
    def left(r): return r.vt.kit or r.vt.data or r.vt.alt or r.vt.un
    for repo in sys.argv[1:] or [mine]:
      for w,h in sizes*3:
        r=ZP(repo,w,h,False); assert r.ready(); log=[]; n=0
        for i in range(80):
          k=random.choice(keys); r.key(k,.03); log.append(k)
          if i%20==19: r.resize(*random.choice(((100,28),(155,40),(w,h)))); log.append('resize')
          ok=r.same(); tx=r.check(); tot+=1; seen+=len(r.vt.shown())>0
          if not ok or tx:
              n+=1
              if n<3: print(repo,w,h,i,'pictures',ok,'text',tx[:2],log[-4:])
        r.key('\x07\x07\x07q'); e=r.end(10)
        if e or left(r): n+=1; print(repo,w,h,'exit',e,'left',left(r))
        bad+=n
    for how in ('q','an internal error','SIGTERM'): # leave while a picture is on the screen
      for w,h in sizes:
        r=ZP(mine,w,h,False); r.ready(); had=r.same() and len(r.vt.shown())
        if how=='SIGTERM': os.kill(r.pid,15)
        else: r.key({'q':'q'}.get(how,'X'))
        e=r.end(10); ok=had and e!='STUCK' and (e==0)==(how=='q') and not left(r)
        print('left with',how,'at',w,'columns:',had,'cells of pictures, exit',e,'' if ok else 'WRONG'); bad+=not ok
    print('screens',tot,'with pictures',seen,'wrong',bad)
    sys.exit(bad>0)
