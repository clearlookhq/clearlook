import sys,os; sys.path.insert(0,os.path.dirname(os.path.abspath(__file__)))
from kit import *
out,w,h,pct,smp=sys.argv[sys.argv.index('--')+1:][:5]; w,h=int(w),int(h); wide=w>h
fresh(w,h,int(smp),int(pct)); world('#1a6fd0','#b9dcf6',1.0,.5); sun((48,0,-38),4.6,.8); area((2.5,-5,3),(0,1,-3),3,260,'#fff0e0')
wall=mat('wall','#ff5a1f',.92,bump=(5.5,.55,.09)); step=mat('step','#ff6a2c',.9,bump=(9,.35,.04))
# a thick wall with an arch, steps climbing out of it to the sky
cx,rad,spring,base=(0,1.15,-.35,-4.2) if not wide else (2.0,1.2,-.1,-3)
def outline(y):
    v=[(cx-rad,y,base)]+[(cx-rad*math.cos(a/40*math.pi),y,spring+rad*math.sin(a/40*math.pi)) for a in range(41)]+[(cx+rad,y,base)]; return v
import bmesh
def wallmesh():
    W,H=9,8; a=outline(0); n=len(a); v=[];f=[]
    for y in(0,.75): v+=outline(y)
    # front face: fan between the arch and a far frame
    fr=[(-W,0,base)]+[(-W+2*W*i/40,0,H) for i in range(41)]+[(W,0,base)]; s0=len(v); v+=fr
    for i in range(n-1): f.append((i,i+1,n+i+1,n+i)); f.append((s0+i,s0+i+1,i+1,i))
    o=mesh('wall',v,f,wall,smooth=False); return o
wl=wallmesh(); bv=wl.modifiers.new('b','BEVEL'); bv.width=.05; bv.segments=4; bv.limit_method='ANGLE'
for i in range(9):
    z=base+.0+i*.3; y0=.75+i*.45
    v=[(cx+a,y0+b,zz) for zz in(base-1,z) for (a,b) in((-rad*1.5,0),(rad*1.5,0),(rad*1.5,6),(-rad*1.5,6))]
    o=mesh('st',v,[(4,5,6,7),(0,1,5,4),(1,2,6,5),(3,0,4,7)],step,smooth=False); m=o.modifiers.new('b','BEVEL'); m.width=.03; m.segments=3
# one glossy ball resting on the steps
bpy.ops.mesh.primitive_uv_sphere_add(segments=96,ring_count=48,radius=.42,location=(cx+.35,.75+6*.45+.1,base+5*.3+.3+.42)); ball=bpy.context.object; bpy.ops.object.shade_smooth(); ball.data.materials.append(mat('ball','#ffc928',.4,coat=.5))
camera((0,-9.5,-.6),(0,0,0 if not wide else -.2),50 if not wide else 74)
render(out)
