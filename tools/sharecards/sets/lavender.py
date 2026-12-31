import sys,os; sys.path.insert(0,os.path.dirname(os.path.abspath(__file__)))
from kit import *
out,w,h,pct,smp=sys.argv[sys.argv.index('--')+1:][:5]; w,h=int(w),int(h); wide=w>h
fresh(w,h,int(smp),int(pct)); world('#5a4bc4','#ffc6cf',1.0,.5); sun((66,0,-62),4.6,1.5,'#ffd9b8')
fl=[mat('f%d'%i,c,.6,trans=.35,vary=.25,sheen=.3) for i,c in enumerate(('#7a4be0','#9a6bf2','#5f35c4'))]; stem=mat('stem','#7d9a5c',.6,trans=.2,vary=.2)
rr=random.Random(4)
def stalk(k,n):
    """one stem with its whorls of small buds, as a single mesh"""
    r=random.Random(k); v=[];f=[];m=[]; bx,by=r.uniform(-.12,.12),r.uniform(-.08,.08)
    mid=lambda z:(bx*z*z,by*z*z,z)
    for j in range(13):
        c=mid(j/12*1.5)
        for i in range(6): a=i/6*2*math.pi; v.append((c[0]+.011*math.cos(a),c[1]+.011*math.sin(a),c[2]))
    for j in range(12):
        for i in range(6): f.append((j*6+i,j*6+(i+1)%6,j*6+6+(i+1)%6,j*6+6+i)); m.append(3)
    def bud(p,d,L,W,mi):
        q=Vector(d).to_track_quat('Z','Y'); b=len(v)
        for z,rad in((0,.35),(.3,.95),(.65,.8),(.95,.35),(1,.02)):
            for i in range(n): a=i/n*2*math.pi; x=Vector((math.cos(a)*rad*W,math.sin(a)*rad*W,z*L)); x.rotate(q); v.append(tuple(Vector(p)+x))
        for j in range(4):
            for i in range(n): f.append((b+j*n+i,b+j*n+(i+1)%n,b+j*n+n+(i+1)%n,b+j*n+n+i)); m.append(mi)
    for z0,cnt in [(1.0,5)]+[(1.12+i*.062,11 if i<7 else 11-(i-6)*2) for i in range(11)]:
        for i in range(max(3,cnt)):
            a=i/max(3,cnt)*2*math.pi+r.uniform(-.3,.3); up=r.uniform(.5,1.1); bud(mid(z0+r.uniform(-.018,.018)),(math.cos(a),math.sin(a),up),r.uniform(.075,.105),r.uniform(.019,.027),r.choice((0,0,1,1,2)))
    d=bpy.data.meshes.new('s'); d.from_pydata(v,[],f); d.update(); d.polygons.foreach_set('use_smooth',[True]*len(f))
    for x in fl+[stem]: d.materials.append(x)
    d.polygons.foreach_set('material_index',m); return d
fine=[stalk(k,8) for k in range(6)]; far=[stalk(20+k,4) for k in range(5)]
def put(d,loc,s,tilt=.16):
    o=bpy.data.objects.new('i',d); o.location=loc; o.scale=(s,)*3; o.rotation_euler=(rr.uniform(-tilt,tilt),rr.uniform(-tilt,tilt),rr.uniform(0,6.3)); bpy.context.collection.objects.link(o); return o
# rows running away to the horizon
for row in range(-16,17):
    x0=row*1.5+.75; y=2.2
    while y<60:
        if abs(x0)<3+y*(.95 if wide else .5):
            for _ in range(5 if y<22 else 3): put(rr.choice(fine if y<6 else far),(x0+rr.gauss(0,.27),y+rr.uniform(-.1,.1),-2.25+rr.uniform(-.1,.1)),rr.uniform(.72,1.0),.2)
        y+=.1+y*.006
mesh('g',[(-80,-3,-2.2),(80,-3,-2.2),(80,120,-2.2),(-80,120,-2.2)],[(0,1,2,3)],mat('g','#5b4a3a',.95,bump=(4,1,.3)))
front=[]
spots=[(-.66,-1.95,1.36),(-.4,-2.15,1.3),(-.82,-1.75,1.2),(.2,-2.2,1.25),(.5,-1.8,1.46),(.72,-2.0,1.4),(-.05,-2.35,1.2)] if not wide else [(1.0,-2.6,1.4),(1.35,-2.3,1.75),(1.75,-2.5,1.55),(2.1,-2.2,1.9),(2.5,-2.4,1.7),(2.85,-2.3,1.6),(.7,-2.8,1.3)]
for x,z,s in spots: front.append(put(rr.choice(fine),(x,rr.uniform(-.5,.2),z),s,.1))
camera((0,-6.2,-.2),(0,0,.75 if not wide else .55),50 if not wide else 62,6.1,1.8)
render(out,front)
