import sys,os; sys.path.insert(0,os.path.dirname(os.path.abspath(__file__)))
from kit import *
out,w,h,pct,smp=sys.argv[sys.argv.index('--')+1:][:5]; w,h=int(w),int(h); wide=w>h
fresh(w,h,int(smp),int(pct)); world('#8f9aa6','#c3ccd6',.8,.9)
ox,oz,k=(0,0,1) if not wide else (1.25,.62,.92)
P=lambda x,y,z:(ox+x*k,y*k,oz+z*k)
red=mat('red','#ff5a1f',.22,coat=.6); steel=mat('steel','#d9dde2',.22,metal=1); cream=mat('cream','#f4efe4',.3,coat=.5); coffee=mat('coffee','#2a140a',.08)
inner=mat('inner','#fff1d8',.5); table=mat('table','#9a6640',.42,coat=.25,bump=(3,.25,.01,(1,14,1))); wallm=mat('wallm','#5d6b7a',.9,bump=(60,.25,.01))
def lathe(prof,m,at=(0,0,0),rot=None,n=96):
    v=[];f=[]
    for r,z in prof:
        for i in range(n): a=i/n*2*math.pi; v.append((r*math.cos(a)*k,r*math.sin(a)*k,z*k))
    for j in range(len(prof)-1):
        for i in range(n): f.append((j*n+i,j*n+(i+1)%n,j*n+n+(i+1)%n,j*n+n+i))
    o=mesh('l',v,f,m); o.location=at
    if rot: o.rotation_euler=rot
    b=o.modifiers.new('e','EDGE_SPLIT'); b.split_angle=math.radians(50); return o
F=-1.72
mesh('table',[(-9,-5,oz+F*k),(9,-5,oz+F*k),(9,2.2,oz+F*k),(-9,2.2,oz+F*k)],[(0,1,2,3)],table); mesh('wall',[(-12,2.2,-9),(12,2.2,-9),(12,2.2,9),(-12,2.2,9)],[(0,1,2,3)],wallm)
L=[]
L.append(lathe([(0,.0),(.36,0),(.38,.02),(.38,.05),(.355,.075),(.06,.1),(.045,.16),(0,.16)],red,P(.52,.1,F)))
a,b,c=(.52,.1,F+.14),(.8,.12,-.72),(.16,.06,.1)
for y in(-.035,.035):
    L.append(tube([P(a[0],a[1]+y,a[2]),P(b[0],b[1]+y,b[2])],.016*k,steel,bez=False)); L.append(tube([P(b[0],b[1]+y,b[2]),P(c[0],c[1]+y,c[2])],.016*k,steel,bez=False))
for q,r in((a,.05),(b,.06),(c,.06)):
    bpy.ops.mesh.primitive_cylinder_add(radius=r*k,depth=.13*k,vertices=48,location=P(*q),rotation=(math.pi/2,0,0)); o=bpy.context.object; o.data.materials.append(red); m=o.modifiers.new('b','BEVEL'); m.width=.012; m.segments=3; L.append(o)
tilt=(math.radians(-20),math.radians(30),0); d=Vector((0,0,-1)); d.rotate(Euler(tilt)); top=Vector(P(*c))
sh=[(.0,.1),(.07,.1),(.085,.07),(.09,-.06),(.13,-.1),(.22,-.2),(.31,-.36),(.36,-.54),(.365,-.56)]
L.append(lathe(sh,red,tuple(top),tilt)); L.append(lathe([(r*.96,z-.006) for r,z in sh[3:]],inner,tuple(top),tilt))
bpy.ops.mesh.primitive_uv_sphere_add(radius=.1*k,location=tuple(top+d*.36*k)); bulb=bpy.context.object; e=bpy.data.materials.new('e'); e.use_nodes=True; nt=e.node_tree; nt.nodes.clear(); em=node(nt,'ShaderNodeEmission'); oo=node(nt,'ShaderNodeOutputMaterial'); em.inputs[0].default_value=lin('#ffd08a'); em.inputs[1].default_value=26; nt.links.new(em.outputs[0],oo.inputs[0]); bulb.data.materials.append(e); L.append(bulb)
l=bpy.data.lights.new('s','SPOT'); l.energy=420; l.spot_size=math.radians(98); l.spot_blend=.5; l.color=lin('#ffc98a')[:3]; l.shadow_soft_size=.08; so=bpy.data.objects.new('s',l); so.location=top+d*.45*k; so.rotation_euler=(-d).to_track_quat('Z','Y').to_euler(); bpy.context.collection.objects.link(so)
pl=bpy.data.lights.new('g','POINT'); pl.energy=45; pl.color=lin('#ffc98a')[:3]; pl.shadow_soft_size=.3; po=bpy.data.objects.new('g',pl); po.location=(top.x-.35*k,1.55,top.z-.35*k); bpy.context.collection.objects.link(po)
# a cup of coffee in the light
cup=P(-.36,-.12,F); L.append(lathe([(0,.0),(.15,0),(.165,.02),(.19,.16),(.2,.31),(.19,.315),(.18,.3),(.17,.1),(0,.08)],cream,cup)); L.append(lathe([(0,.27),(.183,.27)],coffee,cup)); L.append(lathe([(0,.0),(.2,0),(.3,.03),(.305,.04),(.2,.02),(0,.02)],cream,P(-.36,-.12,F-.002)))
hx=cup; L.append(tube([(hx[0]-.18*k,hx[1],hx[2]+.26*k),(hx[0]-.33*k,hx[1],hx[2]+.27*k),(hx[0]-.33*k,hx[1],hx[2]+.08*k),(hx[0]-.17*k,hx[1],hx[2]+.09*k)],.022*k,cream))
area((4,-5,3),(0,0,-.6),3,420,'#dfe9ff'); area((-4,-4,2),(0,0,-.6),4,260,'#ffe6cc')
camera((0,-9,-.15),(0,0,0 if not wide else 0),50 if not wide else 66,9,4)
render(out,L)
