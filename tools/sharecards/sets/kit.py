import bpy, math, random, sys
from mathutils import Vector, Euler
R=random.Random(7)
def lin(h):
    h=h.lstrip('#'); c=[int(h[i:i+2],16)/255 for i in (0,2,4)]
    return tuple(x/12.92 if x<=.04045 else ((x+.055)/1.055)**2.4 for x in c)+(1,)
def fresh(w,h,samples=96,scale=100):
    bpy.ops.wm.read_factory_settings(use_empty=True)
    s=bpy.context.scene; s.render.engine='CYCLES'
    p=bpy.context.preferences.addons['cycles'].preferences
    try:
        p.compute_device_type='METAL'; p.get_devices()
        for d in p.devices: d.use=d.type=='METAL'
        s.cycles.device='GPU'
    except Exception as e: print('cpu',e)
    s.cycles.samples=samples; s.cycles.use_denoising=True; s.cycles.adaptive_threshold=.02
    s.cycles.max_bounces=8; s.cycles.transparent_max_bounces=12
    s.render.resolution_x=w; s.render.resolution_y=h; s.render.resolution_percentage=scale
    s.view_settings.view_transform='Khronos PBR Neutral'
    s.render.image_settings.file_format='PNG'
    return s
def node(nt,t,**k):
    n=nt.nodes.new(t)
    for a,b in k.items(): setattr(n,a,b)
    return n
def world(top,low,power=1.0,mid=.35):
    w=bpy.data.worlds.new('w'); bpy.context.scene.world=w; w.use_nodes=True; nt=w.node_tree; nt.nodes.clear()
    g=node(nt,'ShaderNodeNewGeometry'); x=node(nt,'ShaderNodeSeparateXYZ'); r=node(nt,'ShaderNodeValToRGB'); b=node(nt,'ShaderNodeBackground'); o=node(nt,'ShaderNodeOutputWorld')
    m=node(nt,'ShaderNodeMath',operation='MULTIPLY'); m.inputs[1].default_value=-1
    nt.links.new(g.outputs['Incoming'],x.inputs[0]); nt.links.new(x.outputs['Z'],m.inputs[0]); nt.links.new(m.outputs[0],r.inputs[0]); nt.links.new(r.outputs[0],b.inputs[0]); nt.links.new(b.outputs[0],o.inputs[0])
    e=r.color_ramp.elements; e[0].position=0; e[0].color=lin(low); e[1].position=mid; e[1].color=lin(top); b.inputs[1].default_value=power
    return nt,b
def sun(rot,power=4,angle=2,color='#fff1dc'):
    l=bpy.data.lights.new('sun','SUN'); l.energy=power; l.angle=math.radians(angle); l.color=lin(color)[:3]
    o=bpy.data.objects.new('sun',l); o.rotation_euler=Euler([math.radians(a) for a in rot]); bpy.context.collection.objects.link(o); return o
def area(loc,at,size,power,color='#ffffff'):
    l=bpy.data.lights.new('area','AREA'); l.energy=power; l.size=size; l.color=lin(color)[:3]
    o=bpy.data.objects.new('area',l); o.location=loc; o.rotation_euler=(Vector(at)-Vector(loc)).to_track_quat('-Z','Y').to_euler(); bpy.context.collection.objects.link(o); return o
def camera(loc,at,lens=50,focus=None,f=2.8,shift=(0,0)):
    c=bpy.data.cameras.new('cam'); c.lens=lens; c.sensor_fit='VERTICAL'; c.sensor_height=24; c.shift_x,c.shift_y=shift
    o=bpy.data.objects.new('cam',c); o.location=loc; o.rotation_euler=(Vector(at)-Vector(loc)).to_track_quat('-Z','Y').to_euler(); bpy.context.collection.objects.link(o); bpy.context.scene.camera=o
    if focus: c.dof.use_dof=True; c.dof.focus_distance=focus; c.dof.aperture_fstop=f
    return o
def mat(name,color,rough=.5,metal=0,coat=0,trans=0,bump=None,vary=0,spec=.5,sheen=0,grad=None):
    m=bpy.data.materials.new(name); m.use_nodes=True; nt=m.node_tree
    p=next(n for n in nt.nodes if n.type=='BSDF_PRINCIPLED'); o=next(n for n in nt.nodes if n.type=='OUTPUT_MATERIAL')
    p.inputs['Base Color'].default_value=lin(color); p.inputs['Roughness'].default_value=rough; p.inputs['Metallic'].default_value=metal
    p.inputs['Coat Weight'].default_value=coat; p.inputs['Coat Roughness'].default_value=.06; p.inputs['Specular IOR Level'].default_value=spec
    if sheen: p.inputs['Sheen Weight'].default_value=sheen
    col=None
    if vary:
        i=node(nt,'ShaderNodeObjectInfo'); h=node(nt,'ShaderNodeHueSaturation'); h.inputs['Color'].default_value=lin(color)
        mr=node(nt,'ShaderNodeMapRange'); mr.inputs['To Min'].default_value=1-vary; mr.inputs['To Max'].default_value=1+vary
        nt.links.new(i.outputs['Random'],mr.inputs['Value']); nt.links.new(mr.outputs[0],h.inputs['Value']); nt.links.new(h.outputs[0],p.inputs['Base Color']); col=h.outputs[0]
    if grad: # deeper toward the middle, with fine veins
        tc=node(nt,'ShaderNodeTexCoord'); sx=node(nt,'ShaderNodeSeparateXYZ'); rp=node(nt,'ShaderNodeValToRGB'); nt.links.new(tc.outputs['Object'],sx.inputs[0]); nt.links.new(sx.outputs['Y'],rp.inputs[0])
        rp.color_ramp.elements[0].position=.12; rp.color_ramp.elements[0].color=lin(grad); rp.color_ramp.elements[1].position=.75; rp.color_ramp.elements[1].color=lin(color)
        src=rp.outputs[0]
        if col: nt.links.new(src,h.inputs['Color'])
        else: nt.links.new(src,p.inputs['Base Color']); col=src
    if trans:
        t=node(nt,'ShaderNodeBsdfTranslucent'); t.inputs[0].default_value=lin(color); mx=node(nt,'ShaderNodeMixShader'); mx.inputs[0].default_value=trans
        if col: nt.links.new(col,t.inputs[0])
        nt.links.new(p.outputs[0],mx.inputs[1]); nt.links.new(t.outputs[0],mx.inputs[2]); nt.links.new(mx.outputs[0],o.inputs['Surface'])
    if bump:
        sc,st,dist=bump[:3]; tc=node(nt,'ShaderNodeTexCoord'); n=node(nt,'ShaderNodeTexNoise'); n.inputs['Scale'].default_value=sc; n.inputs['Detail'].default_value=8
        mp=node(nt,'ShaderNodeMapping'); 
        if len(bump)>3: mp.inputs['Scale'].default_value=bump[3]
        b=node(nt,'ShaderNodeBump'); b.inputs['Strength'].default_value=st; b.inputs['Distance'].default_value=dist
        nt.links.new(tc.outputs['Object'],mp.inputs[0]); nt.links.new(mp.outputs[0],n.inputs['Vector']); nt.links.new(n.outputs[0],b.inputs['Height']); nt.links.new(b.outputs[0],p.inputs['Normal'])
    return m
def mesh(name,v,f,m=None,smooth=True,sub=0,link=True):
    d=bpy.data.meshes.new(name); d.from_pydata(v,[],f); d.update()
    if smooth: d.polygons.foreach_set('use_smooth',[True]*len(d.polygons))
    o=bpy.data.objects.new(name,d)
    if m: d.materials.append(m)
    if sub: k=o.modifiers.new('s','SUBSURF'); k.levels=sub; k.render_levels=sub
    if link: bpy.context.collection.objects.link(o)
    return o
def tube(pts,r,m,name='tube',closed=False,bez=True,link=True,taper=None):
    c=bpy.data.curves.new(name,'CURVE'); c.dimensions='3D'; c.bevel_depth=r; c.bevel_resolution=6; c.resolution_u=16; c.use_fill_caps=True
    s=c.splines.new('NURBS' if bez else 'POLY'); s.points.add(len(pts)-1)
    for i,p in enumerate(pts):
        s.points[i].co=(*p,1)
        if taper: s.points[i].radius=taper[i]
    if bez: s.order_u=min(4,len(pts)); s.use_endpoint_u=True
    s.use_cyclic_u=closed
    if m: c.materials.append(m)
    o=bpy.data.objects.new(name,c)
    if link: bpy.context.collection.objects.link(o)
    return o
def render(path,front=None):
    """the whole picture, then (front) only those objects, see-through around them"""
    s=bpy.context.scene; s.render.filepath=path+'.png'; bpy.ops.render.render(write_still=True)
    if front:
        hid=[o for o in s.objects if o.type in('MESH','CURVE') and o not in front]
        for o in hid: o.visible_camera=False
        s.render.film_transparent=True; s.render.image_settings.color_mode='RGBA'
        s.render.filepath=path+'-front.png'; bpy.ops.render.render(write_still=True)
        s.render.film_transparent=False; s.render.image_settings.color_mode='RGB'
        for o in hid: o.visible_camera=True
    print('RENDERED',path)
