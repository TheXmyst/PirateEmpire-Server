"""Simulation d'un joueur actif SeaDogs (4 sessions/jour), minute par minute.
Usage: python3 sim_progression.py buildings.json [old|new]
"""
import json, sys, math
d = json.load(open(sys.argv[1])); B = d['buildings']; CURVES = d['build_time_curves']
MODE = sys.argv[2] if len(sys.argv) > 2 else 'new'
VERBOSE = '-v' in sys.argv

# ---------------- paramètres ----------------
if MODE == 'old':
    P = dict(prod_mult=1.0, prod_growth=None, cost_growth=None, time_scale=1.0, free_min=0,
             queues=lambda th: 1, start=dict(wood=2500, stone=2500, gold=3000, rum=1000),
             refund=lambda n, b: (0.5 if n <= (6 if b == 'Hôtel de Ville' else 5) else 0.06) if n <= 8 else 0,
             sloop_at_start=False, daily=False, speed_quest=False, pve=False, curve=None)
else:
    P = dict(prod_mult=3.0, prod_growth=1.20, cost_growth=1.30, time_scale=1.0, free_min=5,
             queues=lambda th: 2 if th >= 3 else 1, start=dict(wood=5000, stone=5000, gold=5000, rum=1000),
             refund=lambda n, b: 0.30 if n <= 5 else 0.10,
             sloop_at_start=True, daily=True, speed_quest=True, pve=True, curve='new')

# nouvelle courbe de chronos (secondes) pour l'HdV ; les autres = 45 % (production) / 60 % (utilitaires)
def th_time_new(n):
    # points d'ancrage (niveau -> secondes), interpolation géométrique
    anchors = {1: 10, 2: 30, 3: 60, 4: 180, 5: 420, 6: 1200, 7: 2700, 8: 5400, 9: 10800, 10: P.get('a10',18000),
               12: P.get('a12',36000), 15: P.get('a15',86400), 17: P.get('a17',144000), 20: P.get('a20',259200), 25: P.get('a25',518400), 30: P.get('a30',864000)}
    ks = sorted(anchors)
    for a, b in zip(ks, ks[1:]):
        if a <= n <= b:
            return anchors[a] * (anchors[b] / anchors[a]) ** ((n - a) / (b - a))
    return anchors[30]

def bt(b, n):
    if P['curve'] == 'new':
        cat = B[b]['category']
        f = 1.0 if cat == 'townhall' else 0.45 if cat == 'production' else 0.6
        return th_time_new(n) * f
    c = CURVES[B[b]['category']]
    return c['early_base'] * c['early_factor'] ** (n - 1) if n <= c['pivot'] else c['late_base'] * c['late_factor'] ** (n - c['pivot'])

TARGET = {1:0,2:0.005,3:0.01,4:0.02,5:0.04,6:0.3,7:1,8:1.7,9:2.5,10:3.5,11:5,12:7,13:9.5,14:12.5,15:16,16:20.5,17:26,18:32,19:39,20:47,21:56,22:66,23:77,24:89,25:102,26:116,27:131,28:147,29:164,30:182}
def rho(n):
    return P.get('rho', lambda n: 0.3 if n<=5 else 0.6 if n<=10 else 0.8 if n<=20 else 0.9)(n)
def pack(n):
    # coût total (somme bois+pierre+or) pour monter tout au niveau n
    lvh = {b: n-1 for b in B}
    p = prod(lvh) if n>1 else prod({b:1 for b in B})
    per_day = P.get('inc_h', 42) * (p['wood']+p['stone']+p['gold'])
    days = max(TARGET[n]-TARGET[n-1], 0.01) if n>1 else 0.01
    return max(rho(n) * per_day * days, P.get('pack_min', 1500)*1.3**(n-1))
BASE_TOT = {b: sum(v for k,v in B[b]['base_cost'].items() if k!='rum') for b in B}
SHARE_TOT = sum(BASE_TOT[b] for b in B if b!='Tavern')
def cost(b, n):
    if P.get('table'):
        tot = pack(n) * BASE_TOT[b] / SHARE_TOT
        out = {k: tot * v / BASE_TOT[b] for k,v in B[b]['base_cost'].items() if k!='rum'}
        if 'rum' in B[b]['base_cost']: out['rum'] = 0.2*out.get('gold',0)
        return out
    g = P['cost_growth'] or B[b]['cost_growth']
    if b == 'Hôtel de Ville' and P['cost_growth']: g = P['cost_growth'] + 0.02
    return {k: v * g ** (n - 1) for k, v in B[b]['base_cost'].items()}

PRODB = {'Scierie': 'wood', 'Carrière': 'stone', "Mine d'Or": 'gold', 'Distillerie': 'rum'}
def prod(lv):
    r = dict(wood=0, stone=0, gold=0, rum=0)
    for b, res in PRODB.items():
        n = lv[b]
        if n:
            g = P['prod_growth'] or B[b]['production_growth']
            r[res] += B[b]['base_production'] * P['prod_mult'] * g ** (n - 1)
    return r

def maxl(th):
    return 30 if th >= 26 else 25 if th >= 21 else 20 if th >= 16 else 15 if th >= 11 else 10 if th >= 6 else 5 if th >= 3 else 3 if th >= 1 else 0

ORDER = ['Hôtel de Ville', 'Scierie', "Mine d'Or", 'Carrière', 'Entrepôt', 'Distillerie', 'Académie', 'Chantier Naval', 'Milice', 'Infirmary', 'La Chambre des Plans']
UNLOCK = {'Carrière': 2, 'Distillerie': 2, 'Académie': 3, 'Chantier Naval': 4, 'Milice': 4, 'Infirmary': 4}

# ---------------- sessions (début jour 0 à 18h) ----------------
def sessions(days):
    out = [(0, 60)]  # première session : 60 min (tutoriel)
    out.append((270, 10))  # 22h30
    for dd in range(1, days):
        base = dd * 1440 - 1080  # minuit du jour dd = 360 min après le départ... départ 18h -> minuit = +360
        base = 360 + (dd - 1) * 1440
        for h, dur in ((8 * 60, 10), (12 * 60 + 30, 10), (18 * 60, 15), (22 * 60 + 30, 10)):
            out.append((base + h, dur))
    return out

# ---------------- revenus annexes (nouveau système) ----------------
def hourly_ref(lv):
    p = prod(lv); return (p['wood'] + p['stone'] + p['gold']) / 3

def fleet_cargo(th):
    # cale totale des flottes envoyées : sloop offert, 2e sloop HdV4, brigantin HdV6, frégate HdV10, galion HdV18
    return 500 if th < 4 else 1000 if th < 6 else 2200 if th < 10 else 3700 if th < 18 else 8700 if th < 25 else 16700

SEA_RATE_PER_H = 1500  # débit moyen spot (bois/pierre ~1080-2160/h, or moitié)

# ---------------- simulation ----------------
def affordable(lv, res, queues):
    th = lv['Hôtel de Ville']; busy = {q[0] for q in queues}; ml = maxl(th)
    cands = [b for b in ORDER if b != 'Hôtel de Ville' and b not in busy and lv[b] < min(ml, max(th, 1)) and th >= UNLOCK.get(b, 1)]
    if th == 0 or not cands:
        if 'Hôtel de Ville' in busy: return True
        b = 'Hôtel de Ville'
    else:
        b = min(cands, key=lambda x: (lv[x], ORDER.index(x)))
    return all(res[k] >= v for k, v in cost(b, lv[b] + 1).items())
GATE={i:{'res':0,'time':0,'away':0} for i in range(0,31)}
ST={'fail':False}
def run(days=200, target_th=30):
    res = dict(P['start'])
    for k,v in P.get('tuto',{}).items(): res[k]+=v
    lv = {b: 0 for b in B}; lv['Tavern'] = 0
    queues = []  # [b, n, finish_min]
    speed = 0.0  # minutes d'accélérateurs en stock
    speed_got = 0.0; speed_used = 0.0
    marks = {}; idle_res = 0; idle_slots = 0
    last_return = 0
    sess = sessions(days)
    last_day = -1
    sea_on = P['sloop_at_start']
    t_prev = 0
    for (s0, dur) in sess:
        # accrual offline
        for t in range(t_prev, s0 + dur):
            p = prod(lv)
            for k in p: res[k] += p[k] / 60
            # chantiers qui finissent seuls
            for q in list(queues):
                if q[2] <= t:
                    lv[q[0]] = q[1]; queues.remove(q)
                    f = P['refund'](q[1], q[0])
                    for k, v in cost(q[0], q[1]).items(): res[k] += v * f
                    if P['speed_quest']:
                        g = P.get('bq_speed',0.3) * bt(q[0], q[1]) / 60  # quête de bâtiment : 30 % du chrono en accélérateurs
                        speed += g; speed_got += g
                    if q[0] == 'Hôtel de Ville':
                        marks[q[1]] = t
            th_ = lv['Hôtel de Ville']
            if len(queues) >= P['queues'](th_): GATE[th_]['time'] += 1
            elif t % 10: pass
            elif t % 10 == 0 and not affordable(lv, res, queues): GATE[th_]['res'] += 10
            elif t % 10 == 0: GATE[th_]['away'] += 10
            else: GATE[th_]['away'] += 1
            in_session = t >= s0
            if not in_session:
                continue
            th = lv['Hôtel de Ville']
            if t == s0:
                # retour des flottes
                if sea_on or th >= 4:
                    gap_h = (s0 - last_return) / 60
                    got = min(fleet_cargo(th), SEA_RATE_PER_H * gap_h * max(1, fleet_cargo(th) / 1000)) if P.get('sea_h') is None else min(gap_h, 4) / 4 * P['sea_h'] * hourly_ref(lv) * 3
                    need = min(('wood', 'stone', 'gold'), key=lambda k: res[k])
                    res[need] += got * 0.5;
                    for k in ('wood', 'stone', 'gold'):
                        if k != need: res[k] += got * 0.25
                    last_return = s0
                day = (s0 + 1080) // 1440
                if P['daily'] and day != last_day and th >= 3:
                    last_day = day
                    h = hourly_ref(lv)
                    for k in ('wood', 'stone', 'gold'): res[k] += P.get('daily_h',4) * h  # quêtes du jour + coffre d'activité
                    g = P.get('daily_speed',lambda th: 60+15*th)(th)  # minutes d'accélérateurs par jour
                    speed += g; speed_got += g
                if P['pve'] and th >= 2:
                    h = hourly_ref(lv)
                    for k in ('wood', 'stone', 'gold'): res[k] += P.get('pve_h',0.5) * h  # 1-2 victoires PvE par session
            if t == s0 + 30 and s0 == 0 and P['sloop_at_start']:
                # 2e voyage pendant la première session
                for k in ('wood', 'stone', 'gold'): res[k] += 500 / 3
            # fin gratuite
            for q in list(queues):
                if q[2] - t <= P['free_min']:
                    q[2] = t
            # accélérateurs : le joueur les dépense dès qu'il peut finir un chantier
            for q in sorted(queues, key=lambda q: q[2]):
                rem = q[2] - t - P['free_min']
                if rem > 0 and speed >= rem:
                    speed -= rem; speed_used += rem; q[2] = t
            # lancer des chantiers
            while len(queues) < P['queues'](th):
                busy = {q[0] for q in queues}
                ml = maxl(th)
                cands = [b for b in ORDER if b != 'Hôtel de Ville' and b not in busy and lv[b] < min(ml, max(th, 1)) and th >= UNLOCK.get(b, 1)]
                if th == 0 or not cands:
                    if 'Hôtel de Ville' in busy: break
                    b = 'Hôtel de Ville'
                else:
                    b = min(cands, key=lambda x: (lv[x], ORDER.index(x)))
                n = lv[b] + 1
                c = cost(b, n)
                if all(res[k] >= v for k, v in c.items()):
                    for k, v in c.items(): res[k] -= v
                    queues.append([b, n, t + bt(b, n) / 60])
                else:
                    ST['fail'] = True
                    break
                ST['fail'] = False
        t_prev = s0 + dur
        if lv['Hôtel de Ville'] >= target_th: break
    return marks, speed_got, speed_used

import os
for kv in os.environ.get('OV','').split(';'):
    if kv: k,v=kv.split('=',1); P[k]=eval(v)
marks, sg, su = run()
for k in sorted(marks):
    m = marks[k]
    if k in (2, 3, 4, 5, 6, 7, 8, 9, 10, 12, 14, 15, 16, 17, 18, 20, 22, 25, 28, 30):
        print(f"HdV {k:2d} : {m/60:7.1f} h = jour {m/1440:6.1f}")
print(' '.join(f"{k}:R{round(100*v['res']/max(1,sum(v.values())))}/T{round(100*v['time']/max(1,sum(v.values())))}" for k,v in GATE.items() if sum(v.values())))
print('accélérateurs gagnés %.0f h, utilisés %.0f h' % (sg / 60, su / 60))
