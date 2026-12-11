# Economy System Documentation

## Overview
The Economy System manages building costs, build times, and production rates using a data-driven approach with exponential growth formulas.
It supports levels 1 to 30.

## Configuration
**File:** `server/configs/buildings.json`

Format:
```json
{
  "buildings": {
    "BuildingName": {
      "base_cost": { "wood": 100, "stone": 50 },
      "cost_growth": 1.15,
      "base_build_time": 60,
      "time_growth": 1.14,
      "base_production": 60, // Per Hour
      "production_growth": 1.12
    }
  }
}
```

## Tables par niveau (lot 1)

Depuis le lot 1, chaque bâtiment a une table `levels` (coût et chrono de
chaque niveau, de 1 à 30), générée par `tools/balance/generate_buildings.py`.
Quand une table existe, elle remplace les formules ci-dessous pour le coût et
le chrono ; la production et le stockage restent calculés par formule.
Voir `docs/progression.md` pour la courbe visée et les réglages.

Audit du 11/12/2026 : l'or était le goulot du milieu de partie (les
bâtiments demandaient 1,5 x plus d'or que de bois alors que l'île n'en
produit que 1,25 x). À partir du niveau 10, une part de l'or passe sur le
bois, au même total : 2 % au niveau 10, +2 % par niveau, 10 % dès le
niveau 14 (`gold_shift` du générateur). Les technologies T4 et T5 coûtent
désormais 2 x plus d'or que de bois (T4 : 25 k bois, 25 k pierre, 50 k or,
5 k rhum ; T5 : 120 k / 120 k / 240 k / 20 k rhum) ; `tech.json` du client
reste identique à celui du serveur.

## Formulas
Level `n` stats are calculated relative to Base (Level 1) values:

- **Cost**: `BaseCost * (CostGrowth ^ (n-1))`
- **Time**: `BaseTime * (TimeGrowth ^ (n-1))`
- **Production**: `BaseProduction * (ProductionGrowth ^ (n-1))`

## Code Integration
The system is implemented in `server/internal/economy`.

### Usage
```go
import "github.com/TheXmyst/Sea-Dogs/server/internal/economy"

// Load Config at startup
economy.LoadConfig("configs/buildings.json")

// Get Stats for Level 5
stats, err := economy.GetBuildingStats("Scierie", 5)
if err != nil { ... }

fmt.Println(stats.Cost)
fmt.Println(stats.BuildTime)
fmt.Println(stats.Production) // Per Hour
```

## Legacy Replaced
This system replaces the hardcoded values in `server/internal/gamedata`.
The server logic in `handlers.go` (Construction) and `game_loop.go` (Production) now uses this system.

## Cales et spots de ressources (06/12/2026)

Réglages : `configs/ships.json` (`cargo_capacity`, `harvest_power`) et `economy/balance.go` (`NodeRate*`).

| Navire | Cale | Force de récolte |
|---|---|---|
| Sloop | 1 000 | 0,6 |
| Brigantin | 1 800 | 0,7 |
| Frégate | 2 500 | 0,85 |
| Galion | 5 000 | 1,0 |
| Vaisseau de guerre | 8 000 | 1,4 |

- Débit d'un spot = base (bois/pierre 0,3/s, rhum 0,2/s, or 0,2/s) x richesse (1 à 1,5) x bonus de durée (+1 %/min, x2 après 100 min) x **force de récolte de la flotte** (somme des navires) x (1 + bonus du capitaine).
- Le **rhum de réserve** (jusqu'à 4 h de consommation, `RumReserveHours`) est rangé à part et ne prend pas de place dans la cale (`economy.CargoUsed`). Le rhum au-delà compte normalement. Les tickets ne prennent pas de place.
- La capacité affichée vient de `economy.FillPayload` (une seule source : `configs/ships.json`).
- Ordre de grandeur (richesse moyenne, avant bonus de durée) : 2 sloops 1 620 bois/h, cale pleine en ~1 h ; 3 brigantins 2 800/h, ~1 h 30 ; 4 galions 5 400/h, ~2 h 30 ; 5 vaisseaux de guerre 9 500/h, ~2 h 50.
