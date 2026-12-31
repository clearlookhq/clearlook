import sys,os; sys.path.insert(0,os.path.dirname(os.path.abspath(__file__)))
from kit import *
out,w,h,pct,smp=sys.argv[sys.argv.index('--')+1:][:5]; w,h=int(w),int(h); wide=w>h
s=fresh(w,h,int(smp),int(pct)); world('#5f9fe0','#dff0fb',.9,.5); sun((44,0,-52),6,.7,'#fff0d0')
lm=[mat('l%d'%i,c,.5,trans=.3,vary=.35) for i,c in enumerate(('#2f7d2c','#3f9436','#246a2a'))]; core=mat('core','#173f1a',.95); lawn=mat('lawn','#57a03c',.95,bump=(90,1,.05)); path=mat('path','#efe3c8',.95,bump=(60,.8,.02)); bloom=mat('bloom','#ff8ac6',.5,trans=.3)
rr=random.Random(3)
tiles=[]
for k in range(3): # a handful of leaves, used thousands of times
    v=[];f=[]
    for i in range(16):
        c=Vector((rr.uniform(-.12,.12),rr.uniform(-.12,.12),rr.uniform(-.04,.1))); e=Euler((rr.uniform(-1.1,1.1),rr.uniform(-1.1,1.1),rr.uniform(0,6.3))); L=rr.uniform(.05,.085); n=len(v)
        for p in ((0,-L,0),(L*.45,0,.012),(0,L,0),(-L*.45,0,.012)): q=Vector(p); q.rotate(e); v.append(tuple(c+q))
        f.append((n,n+1,n+2,n+3))
    d=bpy.data.meshes.new('t'); d.from_pydata(v,[],f); d.materials.append(lm[k]); tiles.append(d)
bpy.ops.mesh.primitive_ico_sphere_add(subdivisions=2,radius=.05); bl=bpy.context.object.data; bl.materials.append(bloom); bpy.data.objects.remove(bpy.context.object)
def put(d,loc,n):
    o=bpy.data.objects.new('i',d); o.location=loc; o.rotation_euler=Vector(n).to_track_quat('Z','Y').to_euler(); o.rotation_euler.rotate_axis('Z',rr.uniform(0,6)); o.scale=(rr.uniform(.9,1.3),)*3; bpy.context.collection.objects.link(o); return o
def hedge(x0,y0,x1,y1,H=1.0):
    mesh('c',[(x,y,z) for z in(0,H-.04) for (x,y) in((x0+.04,y0+.04),(x1-.04,y0+.04),(x1-.04,y1-.04),(x0+.04,y1-.04))],[(4,5,6,7),(0,1,5,4),(1,2,6,5),(2,3,7,6),(3,0,4,7)],core,smooth=False)
    d=70
    def face(n,area,f):
        for _ in range(int(area*d)):
            put(rr.choice(tiles),f(rr.random(),rr.random()),n)
            if rr.random()<.02 and n[2]: put(bl,f(rr.random(),rr.random()),n)
    face((0,0,1),(x1-x0)*(y1-y0),lambda a,b:(x0+a*(x1-x0),y0+b*(y1-y0),H))
    face((0,-1,.1),(x1-x0)*H,lambda a,b:(x0+a*(x1-x0),y0,b*H)); face((1,0,.1),(y1-y0)*H,lambda a,b:(x1,y0+a*(y1-y0),b*H)); face((-1,0,.1),(y1-y0)*H*.6,lambda a,b:(x0,y0+a*(y1-y0),b*H))
mesh('g',[(-30,-30,0),(30,-30,0),(30,30,0),(-30,30,0)],[(0,1,2,3)],path)
T=.62
if wide: W=[(-9,3.2,9,3.2+T),(1.0,1.2,9,1.2+T),(1.0,-2.4,1+T,1.8),(2.8,-.6,9,-.6+T),(2.8,-3.4,2.8+T,-.2),(5.2,-3.4,5.2+T,-1.6),(-9,-2.2,-.6,-2.2+T),(-.9,-2.0,-.9+T,2.0),(-9,.6,-2.4,.6+T),(5.2,-2.2,9,-2.2+T)]
else: W=[(-5,4.6,5,4.6+T),(-5,2.8,-1.0,2.8+T),(.6,2.8,5,2.8+T),(.6,.4,.6+T,3.0),(-3.2,1.0,-.6,1.0+T),(-3.2,-3.6,-3.2+T,1.2),(-1.5,-.8,2.6,-.8+T),(2.2,-4,2.2+T,-.4),(-1.5,-3.0,-1.5+T,-.6),(-.2,-2.6,1.0,-2.6+T),(2.2,1.2,5,1.2+T)]
for q in W: hedge(*q)
# a white parasol and a pink ball: someone is here
def parasol(x,y,r):
    n=8; v=[(x,y,1.9)]+[(x+r*math.cos(i/n*2*math.pi),y+r*math.sin(i/n*2*math.pi),1.5) for i in range(n)]
    o=mesh('p',v,[(0,i+1,(i+1)%n+1) for i in range(n)],None,smooth=False); a=mat('pa','#ffffff',.6,trans=.4); b=mat('pb','#ff77bd',.6,trans=.4); o.data.materials.append(a); o.data.materials.append(b)
    for i,p in enumerate(o.data.polygons): p.material_index=i%2
    tube([(x,y,0),(x,y,1.95)],.03,a)
parasol(*( (4.4,.35,.75) if wide else (1.75,.35,.7)))
if wide: camera((-1.5,-7.5,10.5),(.6,.2,0),52)
else: camera((-1.6,-8,12),(0,.3,0),46)
render(out)
