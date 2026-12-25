"""A small terminal: enough to check where text lands."""
import re, unicodedata
class VT:
    def __init__(s,w,h,apple): s.w,s.h,s.apple=w,h,apple; s.g=[[' ']*w for _ in range(h)]; s.x=s.y=0; s.sv=(0,0); s.top,s.bot=0,h-1; s.buf=''; s.un=set(); s.wrap=False; s.last=' '; s.alt=False; s.rep=[]; s.sync=False; s.modes=set(); s.cur_vis=True
    def one(s,c):
        o=ord(c)
        if o==0x200d: return 1 if s.apple else 0
        if o==0xfe0f or unicodedata.category(c) in('Mn','Me','Cf'): return 0
        if 0x1f1e6<=o<=0x1f1ff: return 1
        return 2 if unicodedata.east_asian_width(c) in 'WF' else 1
    def put(s,t):
        i=0
        while i<len(t):
            c=t[i]; n=i+1
            if not s.apple: # joined emoji take two columns
                w=s.one(c)
                while n<len(t) and (s.one(t[n])==0 or 0x1f3fb<=ord(t[n])<=0x1f3ff and w==2 or t[n-1]=='\u200d'): n+=1
                cl=t[i:n]
            else:
                w=s.one(c)
                while n<len(t) and s.one(t[n])==0: n+=1
                cl=t[i:n]
            if w==0: # joins the character before
                i=n; continue
            if s.wrap or s.x+w>s.w: s.x=0; s.nl(); s.wrap=False
            r=s.g[s.y]
            if r[s.x]=='' : # cut a wide character in half
                k=s.x-1
                while k>=0 and r[k]=='': k-=1
                if k>=0: r[k]=' '
            r[s.x]=cl
            for k in range(1,w): r[s.x+k]=''
            k=s.x+w
            while k<s.w and r[k]=='': r[k]=' '; k+=1
            s.last=cl
            if s.x+w>=s.w: s.x=s.w-1; s.wrap=True
            else: s.x+=w
            i=n
    def nl(s):
        if s.y==s.bot: s.up(1)
        elif s.y<s.h-1: s.y+=1
    def up(s,n):
        for _ in range(n): del s.g[s.top]; s.g.insert(s.bot,[' ']*s.w)
    def down(s,n):
        for _ in range(n): del s.g[s.bot]; s.g.insert(s.top,[' ']*s.w)
    R=re.compile(r'\x1b\[([?>=<]?)([0-9;:]*)([ !"$\']*)([@-~])|\x1b\].*?(?:\x07|\x1b\\)|\x1b[P_^].*?\x1b\\|\x1b[()][A-Z0-9]|\x1b[78=>McDE]|[\r\n\b\t\x0e\x0f\x07]|[^\x00-\x1f\x7f]+',re.S)
    def resize(s,w,h):
        s.g=[(r+[' ']*w)[:w] for r in s.g][:h]+[[' ']*w for _ in range(h-len(s.g))]; s.w,s.h=w,h; s.top,s.bot=0,h-1; s.x=min(s.x,w-1); s.y=min(s.y,h-1); s.wrap=False
    def feed(s,t,quiet=False):
        s.buf+=t; p=0
        while p<len(s.buf):
            m=s.R.match(s.buf,p)
            if not m:
                if s.buf[p]=='\x1b' and len(s.buf)-p<4000000: break
                s.un.add(repr(s.buf[p:p+8])); p+=1; continue
            if m.end()==len(s.buf) and m.group(0)[0]>=' ' and not quiet: break # the last character may not be complete
            k=m.group(0); p=m.end()
            if k[0]=='\x1b': s.esc(k,m)
            elif k=='\r': s.x=0; s.wrap=False
            elif k=='\n': s.nl(); s.wrap=False
            elif k=='\b': s.x=max(0,s.x-1); s.wrap=False
            elif k=='\t': s.x=min(s.w-1,(s.x//8+1)*8)
            elif k[0]>=' ': s.put(k)
        s.buf=s.buf[p:]
    def esc(s,k,m):
        if k=='\x1b7': s.sv=(s.x,s.y); return
        if k=='\x1b8': s.x,s.y=min(s.sv[0],s.w-1),min(s.sv[1],s.h-1); s.wrap=False; return # the window can be smaller now
        if k=='\x1bM':
            if s.y==s.top: s.down(1)
            else: s.y-=1
            return
        if k=='\x1b[c': s.rep.append('\x1b[?1;2c' if s.apple else '\x1b[?64;1;2;4;6;17;18;21;22;52c')
        if m.group(4) is None or k[1]!='[': return
        pre,arg,mid,c=m.group(1,2,3,4)
        if c=='m': return
        a=[int(v) if v.isdigit() else 0 for v in arg.replace(':',';').split(';')]; n=max(1,a[0])
        if pre=='?' and c in 'hl':
            for v in a:
                (s.modes.add if c=='h' else s.modes.discard)(v)
                if v==25: s.cur_vis=c=='h'
                if v==1049: s.alt=c=='h'; s.g=[[' ']*s.w for _ in range(s.h)]
            return
        if pre=='?' and c=='p' and not s.apple: s.rep.append('\x1b[?%d;%d$y'%(a[0],2 if a[0] in(2026,1006,2004) else 0)); return
        if pre or mid or c in 'tnuqcgh l'.replace(' ',''): return
        w=s.wrap; s.wrap=False; r=s.g[s.y]
        if c in 'Hf': s.y=min(s.h,n)-1; s.x=min(s.w,max(1,a[1] if len(a)>1 else 1))-1
        elif c=='A': s.y=max(0,s.y-n)
        elif c in 'Be': s.y=min(s.h-1,s.y+n)
        elif c in 'Ca': s.x=min(s.w-1,s.x+n)
        elif c=='D': s.x=max(0,s.x-n)
        elif c=='E': s.x=0; s.y=min(s.h-1,s.y+n)
        elif c=='F': s.x=0; s.y=max(0,s.y-n)
        elif c in 'G`': s.x=min(s.w,n)-1
        elif c=='d': s.y=min(s.h,n)-1
        elif c=='I': s.x=min(s.w-1,(s.x//8+n)*8)
        elif c=='Z': s.x=max(0,((s.x+7)//8-n)*8)
        elif c=='K':
            lo,hi={0:(s.x,s.w),1:(0,s.x+1),2:(0,s.w)}[a[0]]
            for i in range(lo,hi): r[i]=' '
        elif c=='J':
            if a[0]==2: s.g=[[' ']*s.w for _ in range(s.h)]
            elif a[0]==0:
                for i in range(s.x,s.w): r[i]=' '
                for y in range(s.y+1,s.h): s.g[y]=[' ']*s.w
        elif c=='X':
            for i in range(s.x,min(s.w,s.x+n)): r[i]=' '
        elif c=='P': del r[s.x:s.x+n]; r+= [' ']*(s.w-len(r))
        elif c=='@':
            for _ in range(n): r.insert(s.x,' ')
            del r[s.w:]
        elif c=='b': s.wrap=w; s.put(s.last*n)
        elif c=='L':
            t=s.top; s.top=s.y; s.down(min(n,s.bot-s.y+1)); s.top=t
        elif c=='M':
            t=s.top; s.top=s.y; s.up(min(n,s.bot-s.y+1)); s.top=t
        elif c=='S': s.up(n)
        elif c=='T': s.down(n)
        elif c=='r': s.top=n-1; s.bot=(a[1] if len(a)>1 and a[1] else s.h)-1; s.x=s.y=0
        else: s.un.add(k)
    def rows(s): return [''.join(r).rstrip() for r in s.g]
