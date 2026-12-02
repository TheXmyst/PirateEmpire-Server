# PvE : paliers, butin et pertes

Rééquilibrage risque / gain du 02/12/2026. Tous les réglages sont dans
`server/configs/pve.json`. Après une modification, relance le serveur
(`update.sh` copie le dossier `configs`). Le serveur refuse de démarrer si le
fichier est invalide (navire inconnu, pertes au-dessus de 100 %, etc.).

## Les paliers

Une cible par type de navire, chacune calée sur une flotte de 3 navires
(la taille d'une flotte sans technologies) :

| Palier | Composition | Battu par | Bat | Butin | Ticket |
|---|---|---|---|---|---|
| 1 Épaves | 1 sloop abîmé (80 % de coque) | 1 sloop | — | 1 500 (1 000 or, 500 bois) | 5 % |
| 2 Chasseurs | 2 brigantins | 3 brigantins | 3 sloops | 4 500 (1 500 or, 1 200 bois, 900 pierre, 900 rhum) | 20 % |
| 3 Flibustiers | 2 frégates | 3 frégates | 2 brigantins + 1 frégate | 6 750 (2 250 or, 1 800 bois, 1 350 pierre, 1 350 rhum) | 30 % |
| 4 Armada | 1 galion + 2 frégates | 3 galions | 3 frégates | 20 000 (6 000 or, 6 000 bois, 4 000 pierre, 4 000 rhum) | 40 % |

Le combat est presque déterministe : à flottes données, on gagne presque
toujours ou presque jamais. Les tests (`economy/pve_balance_test.go`)
vérifient sur 200 combats que la colonne « Battu par » gagne au moins 90 %
du temps et que la colonne « Bat » gagne au plus 10 %. Si tu changes une
composition ou un moral, relance `go test ./internal/economy/`.

Le butin reste plafonné par la cale (réglage de chargement 100, 125 ou
150 %) : il est taillé pour la flotte prévue chargée à 125-150 %.

Chaque palier a 3 cibles en mer (`targets_per_tier`).

## Les pertes

- **Victoire** : aucun navire ne coule, même tombé à 0 PV
  (`sink_on_victory: false`). La milice reste à bord.
- **Défaite** : chaque navire coule avec `defeat_sink_base` +
  `defeat_sink_intensity` x part de l'ennemi encore debout, soit 10 % pour
  une défaite serrée et 50 % pour une raclée. Toute la milice est perdue et
  le capitaine du navire amiral est blessé (inchangé, voir
  `economy/defeat.go`).

Le PvP garde ses règles (`economy.PvpLossRules` : 30 % + 60 %, un navire à
0 PV coule même en victoire).

## Les champs de pve.json

| Champ | Rôle |
|---|---|
| `label` | nom du palier |
| `names` | noms affichés en mer, tirés au hasard |
| `ships` | composition fixe (types de `ships.json`) |
| `morale` | moral de la flotte ennemie |
| `hull_factor` | coque de départ (1 = pleine) |
| `captain_level_min`, `captain_level_max` | niveau du capitaine ennemi |
| `loot` | butin d'une victoire (`gold`, `wood`, `stone`, `rum`) |
| `ticket_chance` | chance d'un ticket de gacha (0 à 1) |

## Les chances avant d'attaquer

`GET /pve/odds?fleet_id=…&target_id=…` rejoue le combat 20 fois avec la vraie
flotte (capitaine du navire amiral, milice, moral) contre la vraie cible, avec
des graines fixes (le résultat ne change pas d'une demande à l'autre). Réglages
dans `economy/pve_odds.go` :

| Pastille | Victoires simulées |
|---|---|
| Sûr (vert) | 80 % ou plus |
| Serré (orange) | 30 à 79 % |
| Suicide (rouge) | moins de 30 % |

Le client l'affiche dans « Confirmer l'attaque » (avec le butin, la chance de
ticket et les pertes possibles) et au survol d'une cible en mer (composition +
pastille). Il garde chaque réponse une minute par couple cible + flotte, et
redemande à l'ouverture de « Confirmer l'attaque ». L'ancienne estimation
faite par le client (`pve_danger_rating.go`) est supprimée.

## Garde-fous anti-farm

- **Réapparition cible par cible** : une cible battue laisse sa place vide.
  Une nouvelle cible du même palier réapparaît après `respawn_minutes`
  (30 min, 1 h, 2 h, 3 h). Les cibles non battues restent en mer (elles ne
  sont plus toutes remplacées toutes les 10 min). Un redémarrage du serveur
  remet toutes les cibles.
- **Victoires payées par jour** (`daily`) : les `full_rewards` (5) premières
  victoires PvE du jour paient le butin en entier ; les suivantes paient
  `after_cap_factor` (25 %) du butin et de la chance de ticket. Le jour change
  à minuit dans le fuseau `timezone` (Europe/Paris). Les victoires sont
  comptées dans la table `pve_victories` ; les quêtes, l'XP et la réputation
  ne sont pas plafonnées.
- « Confirmer l'attaque » affiche « Victoires payées aujourd'hui : 3/5 », puis
  « Plafond du jour atteint (5/5) : butin à 25 % jusqu'à minuit » avec le
  butin réduit.
