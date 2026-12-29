"""Compares the conflict screen with what a terminal shows, in repositories made for it.
usage: go build -tags inloopdebug -o inloop-debug . && python3 test/terminal/conflicts.py [show]
"""
import random,subprocess,sys
from inloop import *
random.seed(11); tot=bad=starts=0; made=0
def text(who,n):
    s='package main\n\nfunc main() {\n\tprintln("%s")\n}\n\n'%who
    for i in range(n): s+='// one\n// two 日本語\n// three\n'+('// %s %d 👍 café\n'%(who,i))*(i%5+1)
    return s
def conflicted():
    global made
    made+=1; d=S+'/repo%d'%made; os.makedirs(d)
    env=dict(os.environ,GIT_CONFIG_GLOBAL='/dev/null',GIT_CONFIG_NOSYSTEM='1')
    def git(*a,check=True): subprocess.run(['git','-c','user.name=Test','-c','user.email=test@example.com','-c','commit.gpgsign=false',*a],cwd=d,env=env,check=check,capture_output=True)
    def write(who,gone=False):
        open(d+'/a.go','w').write(text(who,2)); open(d+'/long.md','w').write('# Title\n\n'+text(who,30)); open(d+'/image.bin','wb').write(b'\0'+who.encode())
        if gone: os.remove(d+'/gone.txt')
        else: open(d+'/gone.txt','w').write(who+'\n')
        git('add','-A'); git('commit','-qm',who)
    git('init','-qb','main'); write('base'); git('checkout','-qb','feature'); write('right',True); git('checkout','-q','main'); write('left'); git('merge','feature',check=False)
    return d
ed=S+'/editor.sh'
with open(ed,'w') as f: f.write('#!/bin/sh\nprintf "edited\\n" >> "$1"\n[ $# -lt 2 ] || printf "edited\\n" >> "$2"\nprintf "\\033[2Jan editor was here"\n')
os.chmod(ed,0o755)
if sys.argv[1:]==['show']:
    for w,h in ((120,40),(200,40)):
        r=Z(conflicted(),w,h,False); r.ready(); r.key('R',.4); r.key(',',.3); r.show('two sides'); r.key(']',.4); r.key('d',.4); r.show('next'); r.key(']',.4); r.show('third'); r.key('q',.2); r.key('q'); print('exit',r.end())
    sys.exit()
keys=[',','.','<','>','0','x','n','n','p','u','U','i','w','W',']','[','}','{','A','\r','\x1b','q','d','R','R','r','m','y','t','T','?','\x1b[B','\x1b[A','\x16','\x1b[5~','\x1b[H','\x1b[F','\x1b[C','\x1b[D','o','\x1b[<65;60;10M','\x1b[<64;60;20M','\x1b[<0;60;12M\x1b[<0;60;12m','\x1b[<0;30;20M\x1b[<0;30;20m','\x1b[<0;30;18M\x1b[<32;55;20M\x1b[<0;55;20m']
for apple in (True,False):
  for w,h in ((120,30),(200,50),(90,24)):
    r=Z(conflicted(),w,h,apple,dict(GIT_EDITOR=ed)); ok=r.ready(); first=None; n=0; log=[]; gone=False
    r.key('R',.3)
    for i in range(80):
      k=random.choice(keys); log.append(k); log=log[-9:]
      try: r.key(k,.05); quit='\x1b[?1049l' in r.raw[-400:].decode('utf8','replace') and k=='q'
      except OSError: quit=True # q in the diff view ended inloop
      if quit:
        os.waitpid(r.pid,0)
        os.close(r.fd); starts+=1; r=Z(conflicted(),w,h,apple,dict(GIT_EDITOR=ed)); r.ready(); r.key('R',.3); log.append('start')
      if i%20==19: a=random.choice(((100,28),(185,40),(41,12),(w,h))); r.resize(*a); log.append(a); r.read(.25)
      b=r.check(); tot+=1
      if b: n+=1; first=first or (i,repr(log[-4:]),b[:2])
    bad+=n
    if n or not ok or r.vt.un: print(apple,w,h,'ready',ok,'wrong',n,r.vt.un,first)
    os.kill(r.pid,15); e=r.end()
    if e=='STUCK': bad+=1; print('stuck')
print('conflict screens',tot,'wrong',bad,'quits',starts)
