import os,sys,importlib.util,json,io,contextlib
# Config de départ (avant le lot 1) : git show fae3460:server/configs/buildings.json > /tmp/old_buildings.json
F=sys.argv[1] if len(sys.argv)>1 else '/tmp/old_buildings.json'
os.chdir(os.path.dirname(os.path.abspath(__file__)))
def load(mode,ov):
    os.environ['OV']=ov; sys.argv=['sim_progression.py',F,mode]
    spec=importlib.util.spec_from_file_location('m'+mode,'sim_progression.py'); m=importlib.util.module_from_spec(spec)
    with contextlib.redirect_stdout(io.StringIO()): spec.loader.exec_module(m)
    return m
NEW="table=True;prod_mult=2.0;prod_growth=1.15;sea_h=3;refund=lambda n,b: 0.6 if n<=5 else 0.15;tuto=dict(wood=6000,stone=6000,gold=6000);bq_speed=0.1;daily_speed=lambda th:30+10*th;a10=21600;a12=43200;a15=100800;a17=144000;a20=216000;a25=345600;a30=518400;rho=lambda n:0.3 if n<=5 else 1.3"
o=load('old',''); n=load('new',NEW)
print('timeline old', {k:round(v/1440,2) for k,v in o.marks.items()})
print('timeline new', {k:round(v/1440,2) for k,v in n.marks.items()})
print('gates new', {k:(round(100*v['res']/max(1,sum(v.values()))),round(100*v['time']/max(1,sum(v.values())))) for k,v in n.GATE.items()})
print('gates old', {k:(round(100*v['res']/max(1,sum(v.values()))),round(100*v['time']/max(1,sum(v.values())))) for k,v in o.GATE.items()})
def fmt(s):
    s=int(s); 
    if s<60: return f"{s} s"
    if s<3600: return f"{round(s/60)} min"
    if s<86400: return f"{s/3600:.1f} h".replace('.0 h',' h')
    return f"{s/86400:.1f} j"
print('L | TH old cost w/s/g | TH old time | TH new cost w/s/g | TH new time | Scierie old/h | new/h | pack new')
for L in [1,2,3,4,5,6,7,8,10,12,15,17,20,25,30]:
    co=o.cost('Hôtel de Ville',L); cn=n.cost('Hôtel de Ville',L)
    po=o.prod({**{b:0 for b in o.B},'Scierie':L})['wood']; pn=n.prod({**{b:0 for b in n.B},'Scierie':L})['wood']
    print(L, [round(co.get(k,0)) for k in ('wood','stone','gold')], fmt(o.bt('Hôtel de Ville',L)), [round(cn.get(k,0)) for k in ('wood','stone','gold')], fmt(n.bt('Hôtel de Ville',L)), round(po), round(pn), round(n.pack(L)), fmt(n.bt('Scierie',L)))
print('FULL')
def r(x):
    if x<1000: return int(round(x,-1))
    if x<10000: return int(round(x,-2))
    if x<100000: return int(round(x,-3))
    return int(round(x,-4))
for L in range(1,31):
    cn=n.cost('Hôtel de Ville',L); hp=sum(n.prod({**{b:L for b in n.B}}).get(k,0) for k in ('wood','stone','gold'))
    print(L, r(cn['wood']), r(cn['gold']), fmt(n.bt('Hôtel de Ville',L)), fmt(n.bt('Scierie',L)), fmt(n.bt('Académie',L)), r(n.pack(L)), r(hp), n.TARGET[L], round(n.marks.get(L,0)/1440,2))
