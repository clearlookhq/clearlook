import sys,os; sys.path.insert(0,os.path.dirname(os.path.abspath(__file__)))
from kit import *
out,w,h,pct,smp=sys.argv[sys.argv.index('--')+1:][:5]; w,h=int(w),int(h); wide=w>h
fresh(w,h,int(smp),int(pct)); world('#0b57b6','#93c9f3',1.0,.5); sun((50,10,-48),5.2,1)
peel=mat('peel','#ffcf12',.34,coat=.25,bump=(42,.35,.018),vary=.08,spec=.6); leaf=mat('leaf','#2f8a35',.32,trans=.25,vary=.3,coat=.25,bump=(6,.3,.02,(1,8,1))); bark=mat('bark','#6b5a3a',.9,bump=(30,1,.03))
rr=random.Random(5); front=[]
def lemon(loc,size,rot):
    n,mm=64,56; v=[];f=[]
    for j in range(n+1):
        a=j/n*math.pi; c=math.cos(a); z=1.0*c+.3*(abs(c)**13)*(1 if c>0 else -1)*(1 if c<0 else .7); r=.84*math.sin(a)+.001
        for i in range(mm): q=i/mm*2*math.pi; v.append((r*math.cos(q),r*math.sin(q),z))
    for j in range(n):
        for i in range(mm): f.append((j*mm+i,(j+1)*mm+i,(j+1)*mm+(i+1)%mm,j*mm+(i+1)%mm))
    o=mesh('lemon',v,f,peel,sub=1); o.location=loc; o.scale=(size,)*3; o.rotation_euler=rot; return o
def leafo(loc,size,rot):
    v=[];f=[]; nx,ny=8,18
    for j in range(ny+1):
        t=j/ny; wd=.42*math.sin(math.pi*t**.85)**.9+.004
        for i in range(nx+1): u=i/nx*2-1; v.append((u*wd,t*2.2,.16*abs(u)*wd*2.2-.42*t*t+.03*math.sin(t*14)*abs(u)))
    for j in range(ny):
        for i in range(nx): a=j*(nx+1)+i; f.append((a,a+1,a+nx+2,a+nx+1))
    o=mesh('leaf',v,f,leaf,sub=1); o.location=loc; o.scale=(size,)*3; o.rotation_euler=rot; return o
def cluster(cx,cz,s,fr,lem,nl):
    for (x,y,z,k,rot) in lem:
        o=lemon((cx+x*s,y*s,cz+z*s),k*s,rot); 
        if fr: front.append(o)
    for i in range(nl):
        a=i/nl*2*math.pi+rr.uniform(-.2,.2); o=leafo((cx+rr.uniform(-.2,.2)*s,rr.uniform(-.1,.7)*s,cz+(.9+rr.uniform(-.1,.2))*s),rr.uniform(.62,.95)*s,(rr.uniform(-.3,.5),a,rr.uniform(-.5,.5)+rr.choice([0,math.pi])))
        if fr: front.append(o)
if wide:
    cluster(2.0,-.35,.92,True,[(-.75,-.2,-.35,.8,(.1,.25,0)),(.85,0,-.2,.82,(.1,-.35,.4)),(.1,-.7,-1.0,.78,(.3,.1,.2))],11)
    front.append(tube([(1.8,.4,.5),(2.3,.5,1.4),(3.6,.6,2.4),(5,.6,3)],.06,bark))
else:
    cluster(.1,-1.0,.74,True,[(-.8,-.2,-.35,.82,(.1,.25,0)),(.8,0,-.2,.84,(.1,-.35,.4)),(.05,-.75,-1.1,.8,(.3,.1,.2))],10)
    front.append(tube([(.1,.4,-.3),(.65,.5,.2),(1.6,.6,.95),(3.0,.6,1.5)],.06,bark))
    for i in range(4): o=leafo((.95+i*.3,.5,.4+i*.2),.5,(rr.uniform(-.3,.5),rr.uniform(-1.5,1.9),rr.uniform(-.5,.5)))
camera((0,-9,-.4),(0,0,0 if not wide else .1),50 if not wide else 66,8.6,3)
render(out,front)
