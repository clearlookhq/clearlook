import sys,os; sys.path.insert(0,os.path.dirname(os.path.abspath(__file__)))
from kit import *
from mathutils import noise
out,w,h,pct,smp=sys.argv[sys.argv.index('--')+1:][:5]; w,h=int(w),int(h); wide=w>h
fresh(w,h,int(smp),int(pct)); world('#05070c','#2a3242',.8,.45); sun((74,0,-72),3.4,.6,'#dfe8ff')
sand=mat('sand','#8a8f99',.85,bump=(1.0,.0,.0))
nt=sand.node_tree; p=next(n for n in nt.nodes if n.type=='BSDF_PRINCIPLED'); tc=node(nt,'ShaderNodeTexCoord'); wv=node(nt,'ShaderNodeTexWave'); wv.inputs['Scale'].default_value=1.9; wv.inputs['Distortion'].default_value=5; wv.inputs['Detail'].default_value=3; wv.inputs['Detail Scale'].default_value=.7
mp=node(nt,'ShaderNodeMapping'); mp.inputs['Rotation'].default_value=(0,0,.5); b=node(nt,'ShaderNodeBump'); b.inputs['Strength'].default_value=.45; b.inputs['Distance'].default_value=.05
nt.links.new(tc.outputs['Object'],mp.inputs[0]); nt.links.new(mp.outputs[0],wv.inputs[0]); nt.links.new(wv.outputs['Fac'],b.inputs['Height'])
for l in list(p.inputs['Normal'].links): nt.links.remove(l)
nt.links.new(b.outputs[0],p.inputs['Normal'])
def hgt(x,y):
    a=noise.noise((x*.11+3,y*.07,0)); r=1-abs(noise.noise((x*.09+y*.05+8,y*.1,2))); return 2.6*r*r*r+1.2*a+.25*noise.noise((x*.4,y*.3,5))
n=420; v=[];f=[]
for j in range(n+1):
    y=-4+ (j/n)**1.6*70
    for i in range(n+1): x=(i/n-.5)*(24+y*1.6); v.append((x,y,hgt(x,y)-2.6+ -y*.005))
for j in range(n):
    for i in range(n): a=j*(n+1)+i; f.append((a,a+1,a+n+2,a+n+1))
mesh('sand',v,f,sand)
e=bpy.data.materials.new('moon'); e.use_nodes=True; nt=e.node_tree; nt.nodes.clear(); em=node(nt,'ShaderNodeEmission'); o=node(nt,'ShaderNodeOutputMaterial'); nz=node(nt,'ShaderNodeTexNoise'); nz.inputs['Scale'].default_value=2.6; nz.inputs['Detail'].default_value=7; cr=node(nt,'ShaderNodeValToRGB'); cr.color_ramp.elements[0].position=.35; cr.color_ramp.elements[0].color=lin('#b9bcc6'); cr.color_ramp.elements[1].position=.62; cr.color_ramp.elements[1].color=lin('#ffffff'); tc=node(nt,'ShaderNodeTexCoord')
nt.links.new(tc.outputs['Object'],nz.inputs['Vector']); nt.links.new(nz.outputs[0],cr.inputs[0]); nt.links.new(cr.outputs[0],em.inputs[0]); em.inputs[1].default_value=1.1; nt.links.new(em.outputs[0],o.inputs[0])
bpy.ops.mesh.primitive_uv_sphere_add(segments=96,ring_count=48,radius=1,location=((6.5,88,9.6) if not wide else (26,88,15))); m=bpy.context.object; m.scale=((4.4,)*3 if not wide else (5.2,)*3); bpy.ops.object.shade_smooth(); m.data.materials.append(e)
camera((0,-9,1.6),(0,10,3.0 if not wide else 2.6),44 if not wide else 40)
render(out)
