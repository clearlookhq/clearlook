import sys,os; sys.path.insert(0,os.path.dirname(os.path.abspath(__file__)))
from kit import *
out,w,h,pct,smp=sys.argv[sys.argv.index('--')+1:][:5]; w,h=int(w),int(h); wide=w>h
fresh(w,h,int(smp),int(pct)); world('#e9edf2','#f6f6f4',.75,.5); area((-4,-5,6),(0,0,0),3,700); area((5,-2,3),(0,0,0),2,90,'#dfe9ff')
paint=mat('paint','#1487e0',.25,coat=.8,bump=(30,.06,.004)); floor=mat('floor','#e9e8e4',.75)
# a sweep of paper: floor into wall
v=[];f=[]
pr=[(-8,0),(2.6,0)]+[(2.6+1.6*math.sin(a/16*math.pi/2),1.6-1.6*math.cos(a/16*math.pi/2)) for a in range(1,17)]+[(4.2,12)]
for (y,z) in pr: v+=[(-14,y,z),(14,y,z)]
for i in range(len(pr)-1): f.append((2*i,2*i+1,2*i+3,2*i+2))
mesh('floor',v,f,floor)
P=[]
def T(p,r=.035): P.append(tube(p,r,paint))
for sx in(-1,1):
    x=sx*.5
    T([(x*1.05,.62,0),(x,.5,.5),(x*.97,.42,1.0),(x*.97,.5,1.5),(x*.95,.66,2.15),(x*.95,.68,2.25)],.042) # back leg and post
    T([(x*1.08,-.62,0),(x*1.02,-.55,.5),(x,-.5,.9),(x,-.42,1.0),(x,-.2,1.02),(x,.44,1.0)],.042)
    T([(x*1.03,-.58,.42),(x*1.02,.52,.42)],.022)
T([(-.5,-.56,.62),(.5,-.56,.62)],.022); T([(-.5,.5,.55),(.5,.5,.55)],.022)
def slat(y,z,dp,hh,curve,tilt):
    n=24; v=[];f=[]
    for k in(0,1):
        for a in(0,1):
            for i in range(n+1):
                u=i/n*2-1; yy=y+curve*(1-u*u)+(k*.03); zz=z+(a-.5)*hh
                v.append((u*.53,yy+(a-.5)*dp+tilt*(a-.5),zz))
    m=n+1
    for i in range(n):
        f+=[(i,i+1,m+i+1,m+i),(2*m+i,3*m+i,3*m+i+1,2*m+i+1),(i,2*m+i,2*m+i+1,i+1),(m+i,m+i+1,3*m+i+1,3*m+i)]
    f+=[(0,m,3*m,2*m),(n,2*m+n,3*m+n,m+n)]
    o=mesh('slat',v,f,paint,smooth=True); b=o.modifiers.new('b','BEVEL'); b.width=.008; b.segments=3; k=o.modifiers.new('n','WEIGHTED_NORMAL'); P.append(o)
for z,y in((2.1,.62),(1.82,.56),(1.54,.49)): slat(y,z,.04,.17,.09,.02)
for i in range(7): slat(-.44+i*.145,1.06-.015*abs(i-3)*.5,.115,.02,0,0)
e=bpy.data.objects.new('e',None); bpy.context.collection.objects.link(e)
for o in P: o.parent=e
e.rotation_euler=(0,0,math.radians(-32))
if wide: e.location=(1.35,0,0); camera((0,-7.5,1.9),(0,0,1.25),52)
else: e.location=(.15,0,0); e.scale=(1.0,)*3; camera((0,-8.5,1.9),(0,0,1.95),48)
render(out,P)
