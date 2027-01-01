"""Compares the screen that inloop means to draw with what a terminal shows.
usage: go build -tags inloopdebug -o inloop-debug . && python3 test/terminal/screens.py REPOSITORY...
"""
import json,random,subprocess,sys
from inloop import *
random.seed(7); tot=bad=0
keys=['\x0e']*3+['\x16','\x1b[B','\x10','\x1b[5~','n','n','p',']','[','f','s','b','\r','e','E','c','\x1b[H','\x1b[F','\x1b[<65;60;10M','\x1b[<64;60;10M','\x1b[<0;60;12M\x1b[<0;60;12m','\x1b[<0;30;8M\x1b[<0;30;8m','/line\r','F','Fa\x1b[B\r','Fo\x07',':12:3\r',':900\r',':4','\x07','?','2','1','3','\r','}','{','m','z','r','t','T','v','v','\x1bv','\x1b>','\x1b[C','\x1b[C','\x1b[D','\x01','\x05','\x1bf','\x1bb','\x1b[1;3C','x','C','N','P','\t','\x1b[<0;38;9M\x1b[<32;55;9M\x1b[<0;55;9m']
for repo in sys.argv[1:]:
  for apple in (True,False):
    for w,h in ((120,30),(200,50),(90,24)):
      # half of the runs start with a comparison
      r=Z(repo,w,h,apple,args=('-s' if apple else 'show','HEAD~3') if apple==(w==200) else ()); ok=r.ready(); first=None; n=0; log=[]
      for i in range(60):
        k=random.choice(keys); log.append(k); r.key(k,.02)
        if i%20==19: a=random.choice(((100,28),(155,40),(41,12),(w,h))); r.resize(*a); log.append(a); r.read(.25)
        b=r.check(); tot+=1
        if b: n+=1; first=first or (i,repr(log[-3:]),b[:2])
      bad+=n; r.key('\x07\x07\x07q'); e=r.end()
      if n or e or not ok or r.vt.un: print(os.path.basename(repo),apple,w,h,'ready',ok,'wrong',n,'exit',e,r.vt.un,first)

# inloop review, with a stand-in for gh. ssh tries to ask for a password through the terminal.
T=tempfile.mkdtemp(); B=T+'/bin'; R=T+'/repo'; os.mkdir(B); ASK='PASSWORD-PROMPT'
def tool(name,text): open(B+'/'+name,'w').write('#!/bin/sh\n'+text); os.chmod(B+'/'+name,0o755)
E=dict(os.environ,GIT_CONFIG_GLOBAL='/dev/null',GIT_CONFIG_SYSTEM='/dev/null',**{f'GIT_{a}_{b}':'t@t' for a in ('AUTHOR','COMMITTER') for b in ('NAME','EMAIL')})
def git(*a): return subprocess.run(['git','-C',R,*a],env=E,check=True,capture_output=True,text=True).stdout.strip()
os.mkdir(R); git('init','-q','-b','main'); ids=[]
for i in range(3):
    open(R+'/a.go','w').write(''.join(f'line {k}\n' if k%(9-i) else f'// version {i}\n' for k in range(90))); git('add','.'); git('commit','-qm',f'number {i}'); ids.append(git('rev-parse','HEAD'))
git('remote','add','origin','git@github.com:acme/app.git')
BODY='''Words \u65e5\u672c\r
and more

<details>
<summary>Folded \u65e5\u672c notes</summary>
<blockquote><ul><li>In a <b>list</b> \U0001f44d\U0001f3fd</li><li><code>two</code></li></ul></blockquote>

```go
func main() {}
```

</details>

<table><tr><th>Name</th><th>Size</th></tr><tr><td>one</td><td>2</td></tr></table>
'''
def pr(n,title,base,head): return dict(number=n,title=title,author={'login':'octocat'},body=BODY,url=f'https://github.com/acme/app/pull/{n}',baseRefName='main',headRefName='topic',baseRefOid=base,headRefOid=head,isDraft=n==2,createdAt='2026-12-01T10:00:00Z')
json.dump([pr(3,'Not here yet',ids[0],'1'*40),pr(2,'Wide \u65e5\u672c title',ids[1],ids[2]),pr(1,'First',ids[0],ids[1])],open(T+'/list','w'))
def comment(text): return dict(author={'login':'octocat'},createdAt='2026-12-02T10:00:00Z',body=text,url='https://github.com/acme/app',state='SUBMITTED',isMinimized=False,diffHunk='@@\n+x')
def thread(line,*texts): return dict(id=f'T{line}',isResolved=False,isOutdated=False,subjectType='LINE',path='a.go',diffSide='RIGHT',line=line,originalLine=line,comments=dict(totalCount=len(texts),nodes=[comment(t) for t in texts]))
WIDE='Why \u65e5\u672c \U0001f44d\U0001f3fd?\n\n<b>Bold</b> \x1b[2J \u2764\ufe0f\n\n```suggestion\n\tline\n```\n'
json.dump(dict(data=dict(repository=dict(pullRequest=dict(headRefOid=ids[2],reviewThreads=dict(pageInfo=dict(hasNextPage=False,endCursor=None),nodes=[thread(1,WIDE,'A reply'),thread(9,*[WIDE]*9)]))))),open(T+'/threads','w'))
def run(name,result): return dict(name=name,conclusion=result,detailsUrl='https://github.com/acme/app',checkSuite=dict(databaseId=1,createdAt='2026-12-02T10:00:00Z',app={'name':'GitHub Actions'},workflowRun=dict(event='push',workflow={'name':'Tests'})))
json.dump(dict(data=dict(repository=dict(object=dict(statusCheckRollup=dict(contexts=dict(pageInfo=dict(hasNextPage=False,endCursor=None),nodes=[run('\u65e5\u672c \U0001f44d\U0001f3fd \x1b[2J long '*9,'FAILURE'),run('Linux','CANCELLED'),run('Mac',None)])))))),open(T+'/checks','w'))
tool('gh',f'case "$*" in *statusCheckRollup*) cat {T}/checks;; "api graphql"*) cat {T}/threads;; *review-requested*) echo \'[{{"number":1}}]\';; *) cat {T}/list;; esac\n')
tool('editor',f'printf "Mine {WIDE[:6]}\\n\\033[2J\\n" > "$1"\necho written\n')
tool('ssh',f'if (: </dev/tty) 2>/dev/null; then echo {ASK} >/dev/tty; read x </dev/tty; fi\necho "git@github.com: Permission denied (publickey)." >&2\nexit 255\n')
for apple in (True,False):
  for w,h in ((120,30),(200,50)):
    r=Z(R,w,h,apple,env=dict(HOME=tempfile.mkdtemp(),GIT_EDITOR=B+'/editor',PATH=B+':'+os.environ['PATH'],GIT_SSH_COMMAND=B+'/ssh',GIT_CONFIG_GLOBAL='/dev/null'),args=('-r' if apple else 'review',)); wrong=[]
    def see(what):
        global tot
        b=r.check(); tot+=1
        if b or r.row(what)<0 or r.row(ASK)>=0 or ASK.encode() in r.raw: wrong.append((what,b[:2]))
    if not r.ready(): wrong.append('not ready')
    r.read(.5); see('Not here yet'); see('review')
    r.key('\x0e'); r.key('\r',1); see('Permission denied')
    r.key('3'); r.key('\x0e'); r.key('\r',1); see('This is a draft')
    see('\u25b8 Folded'); see('Name \u2502 Size')
    r.key('/Folded\r',.3); r.key('\r',.3); see('\u25be Folded'); see('In a list'); r.key('v',.3); see('<summary>'); r.key('v',.3); see('In a list')
    r.key('/func',.3); see('func main'); r.key('\x07',.3); r.key('\x1b[H',.3)
    see('Comments: 2 unresolved'); see('1 failed, 1 cancelled, 1 not finished at'); see('Tests / Linux'); r.key('N',.4); see('Comment 1 of 2'); r.key('C',.5); see('Suggested change'); see('A reply'); r.key('N',.5); see('Rows 1 to')
    for k in ('\x16','\x16','\x1b[5~','s','C','\x1b[6~'): r.key(k,.3); see('a.go')
    r.key('s',.3); r.key('\x1b[H',.3)
    r.key('N',.3); r.key('C',.3); r.key('a',1); see('It is not sent'); see('2 comments, 1 not sent') if w>150 else see('not sent'); r.key('\x07',.3); r.key('\x0e',.3); r.key('a',1); see('\u25cb'); r.key('C',.5); see('Mine Why'); r.key('\x07',.3); r.key('\x1b[H',.3); see('2 unresolved, 2 not sent'); r.key('S',.6); see('Not sent: 2 comments'); see('Mine Why'); see('Asking GitHub') if r.row('cannot be sent')<0 else see('Esc goes back'); r.key('\x16',.3); see('Not sent: 2'); r.key('\x07',.3); see('2 unresolved, 2 not sent')
    r.key(']',.4); see('version 2'); r.key('1'); r.key('\r',.4); r.key('3',.4); see('version 2'); r.key('3',.3); see('First')
    r.key('\x07\x07q'); e=r.end(); bad+=len(wrong)
    if wrong or e: print('review',apple,w,h,'wrong',wrong,'exit',e); bad+=bool(e)

# inloop review ADDRESS, in a folder that is not in a repository. git reads the project from R.
F=os.path.realpath(tempfile.mkdtemp()); C=F+'/home'; os.mkdir(C)
open(T+'/global','w').write(f'[url "{R}"]\n\tinsteadOf = https://github.com/acme/app\n')
json.dump(dict(pr(1,'First',ids[0],ids[1]),state='OPEN'),open(T+'/one','w'))
tool('gh',f'case "$*" in *statusCheckRollup*) cat {T}/checks;; *"/compare/"*) echo {ids[0]};; "api graphql"*) cat {T}/threads;; *review-requested*) echo \'[]\';; "pr view"*) cat {T}/one;; *) cat {T}/list;; esac\n')
git('config','uploadpack.allowAnySHA1InWant','true'); git('config','uploadpack.allowFilter','true')
for apple in (True,False):
  for w,h in ((120,30),(200,50)):
    for end in ('','/pull/1/files'):
      r=Z(F,w,h,apple,env=dict(PATH=B+':'+os.environ['PATH'],HOME=C,GIT_EDITOR=B+'/editor',GIT_CONFIG_GLOBAL=T+'/global'),args=('-r' if apple else 'review','https://github.com/acme/app'+end)); wrong=[]
      if not r.ready(): wrong.append('not ready')
      r.read(1)
      if not end: see('Not here yet'); r.key('\x0e'); r.key('\r',1)
      see('Name \u2502 Size')
      for k in ('1','2','R'): r.key(k,.2); see('Without a clone')
      r.key(']',.4); see('a.go'); r.key('a',1); see('1 not sent'); r.key('3',.3); see('3 P')
      for i in range(30):
        k=random.choice(keys); r.key(k,.02); b=r.check(); tot+=1
        if b: wrong.append((i,repr(k),b[:2]))
      r.key('\x07\x07\x07q'); e=r.end(); left=os.listdir(C+'/Library/Caches/inloop/projects'); bad+=len(wrong)+bool(e)+len(left)
      if wrong or e or left: print('address',end,apple,w,h,'wrong',wrong[:3],'exit',e,'left',left)

# inloop PATH, in a folder that is not in a repository.
F=os.path.realpath(tempfile.mkdtemp()); os.mkdir(F+'/sub')
open(F+'/README.md','w').write('# Notes \u65e5\u672c\n\nSome *words* and a \U0001f44d.\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n'+'More text to read here.\n\n'*40)
open(F+'/b.txt','w').write(''.join(f'line {i}\t\u65e5\n' for i in range(90))); open(F+'/sub/c.go','w').write('package c\n')
for apple in (True,False):
  for w,h in ((120,30),(200,50),(80,24)):
    for args,first in (((F+'/README.md',),'Some words'),((F+'/b.txt:70:3',),'line 69'),((F,),'1 Files')):
      r=Z(F,w,h,apple,args=args); wrong=[]
      if not r.ready(): wrong.append('not ready')
      r.read(.3); b=r.check(); tot+=1
      if b or r.row(first)<0: wrong.append((first,b[:2]))
      for i in range(40):
        k=random.choice([k for k in keys if k!='1']+['\r']*3); r.key(k,.02); b=r.check(); tot+=1
        if b: wrong.append((i,repr(k),b[:2]))
      r.key('\x07\x07\x07q'); e=r.end(); bad+=len(wrong)+bool(e)
      if wrong or e or r.vt.un: print('path',args,apple,w,h,'wrong',wrong[:2],'exit',e,r.vt.un)

# inloop diff, with two folders and with two files, in a folder that is not in a repository.
F=os.path.realpath(tempfile.mkdtemp()); L=F+'/old'; N=F+'/new'
for side,word in ((L,'before'),(N,'after')):
    os.makedirs(side+'/sub')
    open(side+'/a.go','w').write('package a\n\n'+''.join(f'var v{i} = "{word if i%20==3 else "same"} \u65e5\u672c \U0001f44d\U0001f3fd"\t// {i}\n' for i in range(90)))
    open(side+'/sub/notes.md','w').write(f'# Notes \u65e5\u672c\n\nWords {word}.\n\n| a | b |\n|---|---|\n| 1 | {word} |\n\n'+'More text to read here.\n\n'*40)
    open(side+'/data.bin','wb').write(b'\0'+word.encode())
    open(f'{side}/moved \u65e5\u672c {word}.txt','w').write('The same text\n')
    open(f'{side}/only {word}.txt','w').write(f'Only {word} \x1b[2J\n')
    os.symlink('nowhere '+word,side+'/link')
for apple in (True,False):
  for w,h in ((120,30),(200,50),(80,24)):
    for args,first in (((L,N),('a.go','var v3 ')+('3 Compare',)*(w>150)),((L+'/a.go',N+'/a.go'),('var v3 ','after')),((L+'/sub/notes.md',N+'/sub/notes.md','docs/\u65e5\u672c.md'),('old \u2192 new','Words after')),(('/dev/null',N+'/a.go','a.go'),('+92 -0','package a'))):
      r=Z(F,w,h,apple,args=('-d' if apple else 'diff',*args)); wrong=[]
      if not r.ready(): wrong.append('not ready')
      r.read(.3); b=r.check(); tot+=1
      if b or any(r.row(x)<0 for x in first): wrong.append((first,b[:2]))
      steps=[('1','inloop diff compares'),('2','inloop diff compares')]
      if args[0]==L: steps+=[(']',x) for x in ('data.bin','link','moved','only after','only before','notes.md')]
      for k,what in steps:
        r.key(k,.2); b=r.check(); tot+=1
        if b or r.row(what)<0: wrong.append((k,what,b[:2]))
      for i in range(40):
        k=random.choice(keys); r.key(k,.02)
        if i%20==19: r.resize(*random.choice(((100,28),(155,40),(41,12),(w,h)))); r.read(.25)
        b=r.check(); tot+=1
        if b: wrong.append((i,repr(k),b[:2]))
      r.key('\x07\x07\x07q'); e=r.end(); bad+=len(wrong)+bool(e)
      if wrong or e or r.vt.un: print('diff',args,apple,w,h,'wrong',wrong[:2],'exit',e,r.vt.un)
print('screens',tot,'wrong',bad)
