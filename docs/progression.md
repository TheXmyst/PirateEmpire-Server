# La courbe de progression (lot 1)

Objectif : un rythme dans les standards du genre (jeux de bâtisseur mobiles).
Un joueur actif (4 sessions par jour) doit atteindre :

| Hôtel de Ville | Avant | Maintenant |
|---|---|---|
| 6 | 3,2 jours | 1 heure |
| 10 | 14 jours | 3,4 jours |
| 15 | 31 jours | 16 jours |
| 20 | 59 jours | 48 jours |
| 30 | ~190 jours | ~193 jours |

Le début est beaucoup plus rapide (le joueur voit son île grandir dès la
première session), le milieu de partie est accéléré, la fin reste longue.

## Ce qui bloque le joueur

Avant, presque tout le temps d'attente venait des chronos d'un seul chantier,
pendant que les ressources débordaient. Maintenant, en milieu et fin de
partie : environ la moitié de l'attente vient des chronos, un quart des
ressources (ce qui donne de la valeur à la mer, au pillage et aux caisses) et
un quart du temps passé hors du jeu.

## Les réglages

- **Production** : base x2, croissance 1,15 par niveau (Scierie 240/h, Carrière
  200/h, Mine d'Or 300/h au niveau 1).
- **Coûts et chronos** : une table par niveau dans `buildings.json` (`levels`),
  générée par `tools/balance/generate_buildings.py`. Le coût d'un niveau =
  1,3 x ce que le joueur gagne pendant la durée prévue pour ce niveau (0,3 au
  début). Chronos de l'HdV en paliers : niv. 6 = 20 min, 10 = 6 h, 15 = 1,2 j,
  20 = 2,5 j, 30 = 6 j ; bâtiments de production 45 % de l'HdV, utilitaires 60 %.
- **2 files de construction** dès l'HdV 3 (`economy.SecondQueueTownHall`).
- **Fin gratuite** sous 5 minutes (`items.json`).
- **Stock de base** sans Entrepôt : 20 000 bois et pierre, 25 000 or, 5 000 rhum.
- **Départ** : 5 000 de chaque + coffre de bienvenue (6 000 de chaque et des accélérateurs).
- **Quêtes Bâtiments** jusqu'au niveau 30 : 60 % du coût rendu jusqu'au niveau 5,
  puis 15 %, plus 10 % du chrono en accélérateurs.
- **Bâtiment en travaux** : il garde son niveau actuel (production et
  capacité) jusqu'à la fin du chantier. Avant, un Entrepôt en travaux perdait
  sa capacité et le surplus de ressources disparaissait.

## Refaire les calculs

```bash
# 1. changer TARGET / TH_TIME / rho dans le script, puis :
python3 tools/balance/generate_buildings.py         # réécrit buildings.json
# 2. simuler un joueur actif (ancienne config vs nouvelle) :
git show fae3460:server/configs/buildings.json > /tmp/old_buildings.json
python3 tools/balance/sim_dump.py /tmp/old_buildings.json
# 3. vérifier :
cd server && go test ./...
```

La simulation compte aussi ce qui arrivera dans les lots suivants (quêtes du
jour, PvE, accélérateurs quotidiens) : sans eux, le milieu de partie est un
peu plus lent que le tableau.

## Prérequis des bâtiments et paliers de l'Académie

- Un bâtiment ne dépasse jamais l'HdV, et l'HdV N demande tous les bâtiments construits au niveau N-1. Du coup, dans `buildings.json`, un `req_townhall` ne sert **qu'au niveau 1** (ouverture du bâtiment). Au-delà, il est soit inutile, soit il crée une boucle (ex. Mine d'Or 4 → HdV 5 → Mine d'Or 4, corrigé le 30/11/2026).
- `TestPrerequisitesReachable` (economy/prereq_reachability_test.go) rejoue toute la progression HdV 1 → 30 sans limite de ressources et échoue si un prérequis bloque. Lance `go test ./internal/economy/` après chaque modification de `buildings.json` ou `tech.json`.
- Paliers de recherche (`tech.json`, 13 recherches chacun) :

| Palier | HdV / Académie | Durée | Coût bois / pierre / or / rhum |
| --- | --- | --- | --- |
| 1 | 3 / 1 | 10 min | 200 / 0 / 500 / 0 |
| 2 | 6 / 6 | 4 h | 600 / 600 / 1 500 / 0 |
| 3 | 10 / 10 | 18 h | 3 000 / 3 500 / 9 000 / 0 |
| 4 | 15 / 15 | 2 j | 20 000 / 25 000 / 65 000 / 5 000 |
| 5 | 20 / 20 | 4 j | 90 000 / 120 000 / 300 000 / 20 000 |

  Tout l'arbre prend environ 90 jours (file occupée ~70 % du temps sur la courbe cible). Le client garde une copie dans `client/internal/game/resources/data/tech.json` : la recopier à chaque changement.

## Remettre tout le monde à zéro

Quand l'économie change trop, `admin_tool wipe-progress` remet tous les
joueurs au départ (comptes, îles, amis et chat gardés). Serveur arrêté :

```bash
systemctl stop seadogs
sqlite3 /opt/seadogs/seadogs.db ".backup /opt/seadogs/backups/avant-remise-a-zero.db"
sudo -u seadogs /opt/seadogs/admin_tool wipe-progress -yes -db /opt/seadogs/seadogs.db
systemctl start seadogs
```
