"""Compares the screen that zm means to draw with what a terminal shows.
usage: go build -tags zmdebug -o zm-debug . && python3 test/terminal/screens.py REPOSITORY...
"""
import random,sys
from zm import *
random.seed(7); tot=bad=0
keys=['\x0e']*3+['\x16','\x1b[B','\x10','\x1b[5~','n','n','p',']','[','f','s','b','\r','e','E','c','\x1b[H','\x1b[F','\x1b[<65;60;10M','\x1b[<64;60;10M','\x1b[<0;60;12M\x1b[<0;60;12m','\x1b[<0;30;8M\x1b[<0;30;8m','/line\r','\x07','?','2','1','3','\r','}','{','m','r','t','v','v','\x1bv','\x1b>','\t','\x1b[<0;38;9M\x1b[<32;55;9M\x1b[<0;55;9m']
for repo in sys.argv[1:]:
  for apple in (True,False):
    for w,h in ((120,30),(200,50),(90,24)):
      # half of the runs start with a comparison
      r=Z(repo,w,h,apple,args=('-r','HEAD~3') if apple==(w==200) else ()); ok=r.ready(); first=None; n=0; log=[]
      for i in range(60):
        k=random.choice(keys); log.append(k); r.key(k,.02)
        if i%20==19: a=random.choice(((100,28),(155,40),(41,12),(w,h))); r.resize(*a); log.append(a); r.read(.25)
        b=r.check(); tot+=1
        if b: n+=1; first=first or (i,repr(log[-3:]),b[:2])
      bad+=n; r.key('\x07\x07\x07q'); e=r.end()
      if n or e or not ok or r.vt.un: print(os.path.basename(repo),apple,w,h,'ready',ok,'wrong',n,'exit',e,r.vt.un,first)
print('screens',tot,'wrong',bad)
