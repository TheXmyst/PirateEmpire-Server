#!/usr/bin/env python3
"""Génère les tables de niveaux (coût + chrono) de server/configs/buildings.json.

Pourquoi des tables ? Les jeux du genre règlent chaque niveau à la main ou par
script, au lieu d'une seule formule : ça permet d'avoir des chronos très courts
au début et longs à la fin, sans que les coûts s'envolent.

Règle utilisée (voir docs/progression.md) :
  - TARGET[n] = jour où un joueur actif (4 sessions/jour) doit atteindre l'HdV n ;
  - « monter toute l'île au niveau n » coûte RHO(n) x ce que le joueur gagne
    pendant la durée prévue pour ce niveau ; le joueur gagne ~42 h de
    production de son île par jour (île 24 h + mer 12 h + quêtes du jour 4 h
    + PvE 2 h) ;
  - chaque bâtiment garde sa part du coût total (sa part dans base_cost) ;
  - chrono de l'HdV en paliers (TH_TIME), production = 45 %, utilitaires = 60 %.

Usage (depuis la racine du dépôt) :
    python3 tools/balance/generate_buildings.py            # réécrit buildings.json
    python3 tools/balance/generate_buildings.py --print    # affiche seulement
"""
import json
import math
import os
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
PATH = os.path.join(ROOT, "server", "configs", "buildings.json")
MAX_LEVEL = 30

# Jour (depuis l'inscription) où l'HdV n est atteint par un joueur actif.
TARGET = {1: 0, 2: 0.005, 3: 0.01, 4: 0.02, 5: 0.04, 6: 0.3, 7: 1, 8: 1.7, 9: 2.5, 10: 3.5,
          11: 5, 12: 7, 13: 9.5, 14: 12.5, 15: 16, 16: 20.5, 17: 26, 18: 32, 19: 39, 20: 47,
          21: 56, 22: 66, 23: 77, 24: 89, 25: 102, 26: 116, 27: 131, 28: 147, 29: 164, 30: 182}

# Heures de production de l'île gagnées par jour, toutes sources confondues.
INCOME_HOURS_PER_DAY = 42


def rho(n):
    """Part des revenus de la période que coûte le niveau n (au-delà de 1, les
    ressources deviennent un peu limitantes, ce qui donne de la valeur à la mer
    et au pillage)."""
    return 0.3 if n <= 5 else 1.3


# Chrono de l'HdV (secondes) aux niveaux d'ancrage ; interpolation géométrique.
TH_TIME = {1: 10, 2: 30, 3: 60, 4: 180, 5: 420, 6: 1200, 7: 2700, 8: 5400, 9: 10800, 10: 21600,
           12: 43200, 15: 100800, 17: 144000, 20: 216000, 25: 345600, 30: 518400}
CATEGORY_TIME = {"townhall": 1.0, "production": 0.45, "utility": 0.6}

PRODUCTION_BUILDINGS = ["Scierie", "Carrière", "Mine d'Or"]


def th_time(n):
    keys = sorted(TH_TIME)
    for a, b in zip(keys, keys[1:]):
        if a <= n <= b:
            return TH_TIME[a] * (TH_TIME[b] / TH_TIME[a]) ** ((n - a) / (b - a))
    return TH_TIME[keys[-1]]


def nice(v):
    """Arrondi lisible : 2 à 3 chiffres significatifs."""
    if v <= 0:
        return 0
    if v < 100:
        return int(round(v / 5.0) * 5) or 5
    digits = int(math.floor(math.log10(v))) - 1
    step = 10 ** digits
    if v >= 10000:
        step = 10 ** (digits - 0)
    return int(round(v / step) * step)


def nice_time(s):
    if s < 120:
        return int(round(s / 5.0) * 5) or 5
    if s < 3600:
        return int(round(s / 30.0) * 30)
    if s < 6 * 3600:
        return int(round(s / 60.0) * 60)
    return int(round(s / 300.0) * 300)


def hourly_total(buildings, level):
    """Production horaire bois + pierre + or si tous les producteurs sont au niveau `level`."""
    tot = 0.0
    for b in PRODUCTION_BUILDINGS:
        cfg = buildings[b]
        tot += cfg["base_production"] * cfg["production_growth"] ** (max(level, 1) - 1)
    return tot


# Audit du 11/12 : l'or était le goulot du milieu de partie (demande 1,5 x le
# bois pour une production 1,25 x). À partir du niveau 10, une part de l'or
# passe sur le bois (total inchangé) : 2 % au niveau 10, puis +2 % par niveau
# jusqu'à 10 % au niveau 14 et au-delà.
def gold_shift(n):
    if n < 10:
        return 0.0
    return min(0.10, 0.02 * (n - 9))


def apply_gold_shift(cost, n):
    k = gold_shift(n)
    if k <= 0 or "gold" not in cost or "wood" not in cost:
        return cost
    moved = cost["gold"] * k
    cost["gold"] = nice(cost["gold"] - moved)
    cost["wood"] = nice(cost["wood"] + moved)
    return cost


def package_cost(buildings, n):
    """Coût total (bois + pierre + or) pour monter toute l'île au niveau n."""
    per_day = INCOME_HOURS_PER_DAY * hourly_total(buildings, n - 1)
    days = max(TARGET[n] - TARGET[n - 1], 0.01) if n > 1 else 0.01
    return max(rho(n) * per_day * days, 1500 * 1.3 ** (n - 1))


def main():
    data = json.load(open(PATH, encoding="utf-8"))
    buildings = data["buildings"]

    def base_total(cfg):
        return sum(v for k, v in cfg["base_cost"].items() if k != "rum")

    shares = {name: base_total(cfg) for name, cfg in buildings.items() if name != "Tavern"}
    share_sum = sum(shares.values())

    for name, cfg in buildings.items():
        bt = base_total(cfg)
        levels = []
        max_level = 1 if name == "Tavern" else MAX_LEVEL
        for n in range(1, max_level + 1):
            if name == "Tavern":
                total = package_cost(buildings, 3) * bt / share_sum
            else:
                total = package_cost(buildings, n) * bt / share_sum
            cost = {}
            for res, v in cfg["base_cost"].items():
                if res == "rum":
                    continue
                cost[res] = nice(total * v / bt)
            if "rum" in cfg["base_cost"]:
                cost["rum"] = nice(0.2 * cost.get("gold", total / 3))
            apply_gold_shift(cost, n)
            t = th_time(n) * CATEGORY_TIME.get(cfg.get("category", "utility"), 0.6)
            levels.append({"level": n, "cost": cost, "time": nice_time(t)})
        cfg["levels"] = levels

    if "--print" in sys.argv:
        for n in (1, 3, 5, 6, 7, 8, 10, 12, 15, 20, 25, 30):
            th = buildings["Hôtel de Ville"]["levels"][n - 1]
            print(n, th["cost"], th["time"])
        return

    # Une ligne par niveau, pour que le fichier reste lisible.
    marks = {}
    for name, cfg in buildings.items():
        rows = []
        for i, lv in enumerate(cfg["levels"]):
            key = "@@%s#%d@@" % (name, i)
            marks[key] = json.dumps(lv, ensure_ascii=False)
            rows.append(key)
        cfg["levels"] = rows
    text = json.dumps(data, ensure_ascii=False, indent=4)
    for key, line in marks.items():
        text = text.replace('"%s"' % key, line)
    with open(PATH, "w", encoding="utf-8") as f:
        f.write(text + "\n")
    print("buildings.json mis à jour")


if __name__ == "__main__":
    main()
