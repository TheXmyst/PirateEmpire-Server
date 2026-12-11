# PvE : paliers, butin et pertes

Rééquilibrage risque / gain du 02/12/2026. Tous les réglages sont dans
`server/configs/pve.json`. Après une modification, relance le serveur
(`update.sh` copie le dossier `configs`). Le serveur refuse de démarrer si le
fichier est invalide (navire inconnu, pertes au-dessus de 100 %, etc.).

## Les paliers

Paliers 1 à 4 : une cible par type de navire, calée sur une flotte de
3 navires (la taille d'une flotte sans technologies). Paliers 5 à 9
(07/12/2026) : flottes de 4-5 navires (technologies Amirauté / Grande
Armada), galions puis vaisseaux de guerre (VdG) :

| Palier | Composition | Battu par | Bat | Butin | Ticket |
|---|---|---|---|---|---|
| 1 Épaves | 1 sloop abîmé (80 % de coque) | 1 sloop | — | 1 500 (1 000 or, 500 bois) | 5 % |
| 2 Chasseurs | 2 brigantins | 3 brigantins | 3 sloops | 4 500 (1 500 or, 1 200 bois, 900 pierre, 900 rhum) | 20 % |
| 3 Flibustiers | 2 frégates | 3 frégates | 2 brigantins + 1 frégate | 6 750 (2 250 or, 1 800 bois, 1 350 pierre, 1 350 rhum) | 30 % |
| 4 Armada | 1 galion + 2 frégates | 3 galions | 3 frégates | 9 000 (2 700 / 2 700 / 1 800 / 1 800) + caisses 11 000 (or 5 k, bois 5 k, pierre 1 k) | 40 % |
| 5 Escadre de guerre | 2 galions + 1 frégate (moral 75) | 4 galions | 3 galions | 11 200 (3 400 / 3 400 / 2 200 / 2 200) + caisses 16 000 (2 x or 5 k, bois 5 k, pierre 1 k) | 45 % |
| 6 Flotte de ligne | 3 galions (moral 75) | 5 galions | 5 frégates | 13 500 (4 000 / 4 000 / 2 750 / 2 750) + caisses 22 000 (2 x or 5 k, 2 x bois 5 k, 2 x pierre 1 k) | 50 % |
| 7 Vaisseau amiral | 1 VdG + 2 galions (moral 80) | 3 VdG | 2 VdG + 1 galion | 16 200 (4 900 / 4 900 / 3 200 / 3 200) + caisses 32 000 (or 25 k, bois 5 k, 2 x pierre 1 k) | 60 % |
| 8 Flotte impériale | 2 VdG + 1 galion (moral 85) | 4 VdG | 3 VdG | 18 900 (5 700 / 5 700 / 3 750 / 3 750) + caisses 40 000 (or 25 k, 2 x bois 5 k, pierre 5 k) | 75 % |
| 9 Armada légendaire | 3 VdG (moral 90) | 5 VdG | 4 VdG | 21 600 (6 500 / 6 500 / 4 300 / 4 300) + caisses 60 000 (or 25 k, or 5 k, bois 25 k, pierre 5 k) | 100 % |

Réputation par victoire : 10, 50, 200, 500, 800, 1 200, 1 800, 2 500, 3 500
(`engine/reputation.go`). Sans capitaine ; dans la vraie partie, le
capitaine, son équipement et le duel aident en plus.

Le combat est presque déterministe : à flottes données, on gagne presque
toujours ou presque jamais. Les tests (`economy/pve_balance_test.go`)
vérifient sur 200 combats que la colonne « Battu par » gagne au moins 90 %
du temps et que la colonne « Bat » gagne au plus 10 %. Si tu changes une
composition ou un moral, relance `go test ./internal/economy/`.

Le butin en ressources reste plafonné par la cale (réglage de chargement
100, 125 ou 150 %). Depuis le 11/12/2026, dès le palier 4 il tient dans
~90 % de la cale d'une flotte de la même composition que la cible
(`TestPveLootFitsHold`) ; le reste de la valeur arrive en caisses de
ressources dans le Sac (`loot_items`), hors cale, pour ne plus rien perdre
faute de place. Règle « flotte trop forte » : chaque caisse n'est gardée
qu'avec la probabilité `reward_factor`. La fenêtre « Confirmer l'attaque »
affiche « Dans le Sac : … ».

Les cibles sont communes à toute la mer : voir « Cibles partagées » plus bas.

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
| `loot_items` | caisses données dans le Sac en plus du butin (ids de `items.json` et quantités) |
| `ticket_chance` | chance d'un ticket de gacha (0 à 1) |
| `recommended_ship` | navire conseillé (règle « flotte trop forte ») |
| `captain_rarity` | rareté du capitaine PNJ : `common`, `rare` ou `legendary` (jamais `ultra`) |
| `captain_gear` | pièces d'équipement du capitaine PNJ (ids de `items.json`, une par emplacement) |

## Capitaines PNJ (07/12/2026)

Choix de Kevin : les pirates vont du commun au légendaire, jamais UL, pour que
le PvE ne soit pas un mur (le duel compte surtout en PvP).

| Paliers | Rareté | Niveaux | Pièces |
|---|---|---|---|
| 1-3 | commun | 1-10 / 15-25 / 30-40 | aucune |
| 4 | rare | 40-50 | aucune |
| 5-6 | rare | 50-60 / 55-65 | arme |
| 7 | légendaire | 60-70 | arme |
| 8-9 | légendaire | 65-75 / 70-80 | arme + collier |

Au-delà de 2 pièces, les petits bonus de flotte de l'équipement font tomber le
palier 9 à ~2 % de victoires pour 5 vaisseaux de guerre : on reste à 2.
Simulé : la flotte prévue avec un capitaine commun du même niveau gagne
toujours aux paliers 1 à 8, ~92 % au palier 9 (~78 % sans capitaine).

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

## Cibles partagées par mer (06/12/2026)

Choix de Kevin : tous les joueurs d'une même mer voient **les mêmes cibles**. Premier arrivé, premier servi.

- **Nombre** : 0,6 cible par île de la mer (`sea.targets_per_island`), entre 20 et 36 (`min_targets`, `max_targets`).
- **Répartition** (`share` par palier, arrondi vers le bas, au moins 1 par palier, le reste au palier 1) : 30 / 22 / 15 / 10 / 8 / 6 / 4 / 3 / 2 %. Mer pleine (30 cibles) : 11, 6, 4, 3, 2, 1, 1, 1, 1.
- **Zones**, par rapport au centre de la mer (`zone_radius`, 0 = toute la mer) : paliers 1 et 2 partout, palier 3 à moins de 600, paliers 4-5 à moins de 500, 6-7 à moins de 450, 8-9 à moins de 400.
- **Écarts** : 200 entre deux cibles (`spacing`), 90 avec une île (`island_clearance`). Quand la mer est pleine, l'écart est relâché pour le meilleur point trouvé.
- **Patrouille** : chaque cible se balade dans un rayon de 120 autour de son point (`patrol_radius`) et reste dans la mer (`half_size` = 760).
- **Réapparition** (`respawn_minutes`) : une cible coulée disparaît pour tout le monde et réapparaît ailleurs dans sa zone après 5 min (palier 1), 10 min (2), 20 min (3), 40 min (4), 1 h (5), 1 h 15 (6), 1 h 30 (7), 2 h (8) ou 3 h (9). Plus de recréation générale toutes les 10 minutes, plus de limite de victoires par jour.
- **Trop tard** : une flotte dont la cible a été coulée par un autre rentre au port (ou reste en mer en navigation libre). `/pve/targets` renvoie `sunk` (cibles coulées depuis moins de 15 min, et par qui) ; le client affiche « Trop tard : X a coulé ta cible avant toi ! ».
- **Flotte trop forte** (`strong_fleet`) : si le plus gros navire de la flotte (sloop 1, brigantin 2, frégate 3, galion 4, vaisseau de guerre 5) dépasse le navire conseillé du palier (`recommended_ship` : sloop, brigantin, frégate, galion, galion, galion, puis VdG pour 7 à 9) de 2 rangs ou plus, la victoire ne rapporte que 25 % du butin et de la chance de ticket. Exemple : une frégate sur le palier 1, un galion sur le palier 2, un VdG sur le palier 3. La pastille « Confirmer l'attaque » l'annonce (`reward_pct`).
- Le « Navire perdu » du tutoriel reste propre à chaque joueur. Le boss du jour était déjà commun.
- Les cibles vivent en mémoire : un redémarrage du serveur en recrée de nouvelles.

## Haute mer, Krakens immobiles et contournement des îles (11/12/2026)

- **Haute mer** : anneau carré autour des îles, entre `sea.high_sea_inner` (900) et `sea.high_sea_outer` (1 350) du centre de la mer. Les paliers marqués `high_sea` (5 à 9) et toutes les élites y apparaissent. Rien n'apparaît à moins de `sea.gate_clearance` (200) du passage vers l'océan primordial. Les paliers 1 à 4 sont étalés sur toute la zone des îles (`zone_radius` 0).
- **Krakens** : immobiles (vitesse 0, destination = position). `speed_factor` n'est plus utilisé.
- **Contournement des îles** : paquet `seanav` (en double, identique, dans `server/internal/seanav` et `client/internal/seanav`). Une île = ellipse de 82 x 52 autour de son centre. Route libre : ligne droite comme avant ; sinon chemin A* sur une grille de 10, lissé en lignes droites, retenu par navire. L'île de départ (son port) et celle d'arrivée (île attaquée) ne gênent pas. Utilisé par le serveur (flottes des joueurs : navigation, récolte, retour, attaque, poursuites ; cibles PvE) et par le client pour la prédiction à l'écran.
- **Étiquettes en mer** : pastille d'une ligne (badge du palier ou niveau d'élite + nom) ; le cadre complet revient au survol et quand on zoome de près (x1,8). Quand des étiquettes se chevauchent, la plus importante reste (survol > ton île > épave du tuto > boss > tes flottes > élites > flottes des joueurs > îles > paliers).
