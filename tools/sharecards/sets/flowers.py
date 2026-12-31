import sys,os; sys.path.insert(0,os.path.dirname(os.path.abspath(__file__)))
from kit import *
out,w,h,pct,smp=sys.argv[sys.argv.index('--')+1:][:5]; w,h=int(w),int(h); wide=w>h
PET='#f25aa8'; DEEP='#c9277f'
s=fresh(w,h,int(smp),int(pct))
world('#0a4db0','#8cc4f2',1.0,.55); sun((52,12,-60),5.5,1.2)
petal=mat('petal',PET,.5,trans=.45,vary=.18,bump=(9,.35,.012,(14,1,1)),sheen=.2,grad=DEEP)
core=mat('core','#f3b51d',.8,bump=(60,1,.02)); stem=mat('stem','#5d8f2f',.55,trans=.15); leafm=mat('leaf','#6fa03a',.6,trans=.4,vary=.35)
# one petal: broad, its end cut in teeth, cupped, with soft ribs
def petalmesh(k):
    nx,ny=12,16; v=[];f=[]; rr=random.Random(k)
    cup=rr.uniform(.10,.2); tw=rr.uniform(-.12,.12); ph=rr.uniform(0,6)
    for j in range(ny+1):
        t=j/ny; wd=.5*(math.sin(min(1,t*1.12)*math.pi*.62)**.8)*(1 if t<.8 else 1-((t-.8)/.2)**2*.28)+.03
        for i in range(nx+1):
            u=i/nx*2-1
            tooth=.045*math.cos(u*math.pi*2.6)*max(0,(t-.75)/.25)
            y=.16+t*1.25+tooth-abs(u)**2.2*.1*t
            z=cup*t*1.2-.28*t*t+abs(u)**2*.09*(1-t*.4)+.018*math.cos(u*9)*t+.03*math.sin(t*5+ph+u*2)*t+tw*u*t*.5
            v.append((u*wd,y,z))
    for j in range(ny):
        for i in range(nx): a=j*(nx+1)+i; f.append((a,a+1,a+nx+2,a+nx+1))
    d=bpy.data.meshes.new('p%d'%k); d.from_pydata(v,[],f); d.update(); d.polygons.foreach_set('use_smooth',[True]*len(d.polygons)); d.materials.append(petal); return d
PM=[petalmesh(k) for k in range(5)]
bpy.ops.mesh.primitive_uv_sphere_add(segments=12,ring_count=8,radius=.035); bead=bpy.context.object.data; bead.materials.append(core); bpy.data.objects.remove(bpy.context.object)
def link(o,par=None):
    bpy.context.collection.objects.link(o)
    if par: o.parent=par
    return o
def flower(loc,size,face,rr,detail=True):
    """face: where the bloom looks"""
    e=link(bpy.data.objects.new('f',None)); e.location=loc; e.scale=(size,)*3; e.rotation_euler=Vector(face).to_track_quat('Z','Y').to_euler(); e.rotation_euler.rotate_axis('Z',rr.uniform(0,6))
    l=[]
    for i in range(8):
        o=link(bpy.data.objects.new('petal',rr.choice(PM)),e); o.rotation_euler=(rr.uniform(-.1,.16),rr.uniform(-.1,.1),i*math.pi/4+rr.uniform(-.07,.07)); o.location.z=.015*(i%2); l.append(o)
    for i in range(70 if detail else 22):
        a=i*2.39996; r=.2*math.sqrt(i/(70 if detail else 22)); o=link(bpy.data.objects.new('b',bead),e); o.location=(r*math.cos(a),r*math.sin(a),.09-r*r*1.4+rr.uniform(0,.03)); o.scale=(1.15,1.15,1.7) if detail else (2,2,2); l.append(o)
    # down the stem
    p=Vector(loc); n=Vector(face).normalized(); g=Vector((loc[0]+rr.uniform(-.5,.5),loc[1]+rr.uniform(0,.4),-3.5))
    l.append(tube([tuple(p-n*.02*size),tuple(p-n*.5*size),tuple(p.lerp(g,.35)+Vector((rr.uniform(-.1,.1),0,0))),tuple(g)],.028*size,stem,'stem'))
    return l
def frond(loc,size,rr):
    l=[]
    main=Vector((rr.uniform(-.35,.35),rr.uniform(-.2,.2),1)).normalized()
    b=Vector(loc); l.append(tube([tuple(b),tuple(b+main*size*.5),tuple(b+main*size+Vector((rr.uniform(-.2,.2),0,-.05)))],.011*size,leafm))
    for k in range(7):
        t=.25+k*.1; q=b+main*size*t
        for sd in(-1,1):
            d=Vector((sd*.7,rr.uniform(-.4,.4),.75)).normalized()*size*.3*(1.1-t*.6); l.append(tube([tuple(q),tuple(q+d*.6),tuple(q+d+Vector((0,0,.04)))],.0055*size,leafm))
    return l
rr=random.Random(11)
front=[]
if wide: hero=[((-1.25,0,.1),.62,(-.15,-1,.55)),((1.75,.1,.95),.8,(-.3,-1,.5)),((2.75,.6,.2),.6,(.2,-1,.8)),((.7,.5,-.25),.5,(.1,-.8,1))]
else: hero=[((-.62,0,.12),.36,(-.1,-1,.75)),((.66,.1,.52),.4,(-.35,-1,.42)),((.1,.4,-.3),.32,(.2,-.8,1)),((.95,.6,-.42),.33,(-.2,-1,.6)),((-1.0,.5,-.7),.33,(.2,-1,.7))]
for loc,sz,fc in hero: front+=flower(loc,sz,fc,rr)
# the field behind, softer as it goes
for i in range(420):
    y=rr.uniform(1.5,22); half=(2.2+y*.42)*(2 if wide else 1); x=rr.uniform(-half,half)
    flower((x,y,rr.uniform(-1.55,-.75)+y*.012),rr.uniform(.22,.34),(rr.uniform(-.6,.6),-.8,rr.uniform(.5,1.6)),rr,y<5)
for i in range(420):
    y=rr.uniform(.8,14); half=(1.8+y*.4)*(2 if wide else 1)
    frond((rr.uniform(-half,half),y,-2.2),rr.uniform(1.0,1.9),rr)
g=mesh('ground',[(-60,-2,-2.1),(60,-2,-2.1),(60,90,-1.2),(-60,90,-1.2)],[(0,1,2,3)],mat('g','#4c7a24',.95,bump=(3,1,.3)))
camera((0,-6.2,-.35),(0,0,.95 if not wide else .75),50 if not wide else 62,6.2,1.3)
render(out,front)
