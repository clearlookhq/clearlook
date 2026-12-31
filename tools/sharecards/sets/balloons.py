import sys,os; sys.path.insert(0,os.path.dirname(os.path.abspath(__file__)))
from kit import *
out,w,h,pct,smp=sys.argv[sys.argv.index('--')+1:][:5]; w,h=int(w),int(h); wide=w>h
fresh(w,h,int(smp),int(pct)); nt,b=world('#0d56b8','#9ccdf4',1.0,.5); sun((50,15,-50),5,1.5)
# soft high clouds, only where the sky is low
red=mat('red','#e3122b',.12,coat=1,trans=.12); string=mat('string','#f4f0ea',.7)
rr=random.Random(4); front=[]
def balloon(loc,size,tilt):
    n,mm=48,64; v=[];f=[]
    for j in range(n+1):
        a=j/n*math.pi; r=math.sin(a); z=math.cos(a)
        if z<0: z*=1.28; r*=(1-.16*(-z/1.28)**1.6)
        for i in range(mm): q=i/mm*2*math.pi; v.append((r*math.cos(q),r*math.sin(q),z))
    for j in range(n):
        for i in range(mm): f.append((j*mm+i,j*mm+(i+1)%mm,(j+1)*mm+(i+1)%mm,(j+1)*mm+i))
    o=mesh('b',v,f,red); 
    k=mesh('k',[(x*math.cos(i/24*2*math.pi),x*math.sin(i/24*2*math.pi)*1,z) for (x,z) in ((.03,-1.25),(.055,-1.3),(.05,-1.33),(.15,-1.43),(.13,-1.45)) for i in range(24)],[(j*24+i,j*24+(i+1)%24,(j+1)*24+(i+1)%24,(j+1)*24+i) for j in range(4) for i in range(24)],red,sub=1)
    e=bpy.data.objects.new('e',None); bpy.context.collection.objects.link(e); e.location=loc; e.scale=(size,)*3; e.rotation_euler=tilt
    t=tube([(0,0,-1.32),(.06,0,-2),(-.08,.02,-3),(.12,0,-4.4),(0,0,-7)],.008,string)
    for x in(o,k,t): x.parent=e
    return [o,k,t]
if wide: l=[((1.55,0,-.2),.95,(.1,.16,0)),((3.1,1.5,1.0),.8,(.05,-.14,0)),((-2.9,5,-1.9),.8,(0,.1,0)),((4.6,7,-1.4),.8,(0,.1,0))]
else: l=[((.62,0,-1.45),.82,(.1,.16,0)),((-1.0,1.2,-2.2),.78,(.05,-.2,0)),((1.9,6,2.9),.7,(0,-.1,0)),((-2.6,9,.6),.7,(0,.2,0))]
for i,(a,s_,t) in enumerate(l):
    q=balloon(a,s_,t)
    if i<2: front+=q
camera((0,-9,-1.2),(0,0,.35 if not wide else .2),50 if not wide else 70,9,2.2)
render(out,front)
