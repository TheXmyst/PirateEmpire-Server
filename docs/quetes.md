# Les quêtes de progression

Le journal de quêtes guide le joueur du premier bâtiment jusqu'à ses premières
victoires en mer. Il y a **414 quêtes** en trois familles :

| Famille | Combien | Comment elles s'ouvrent |
|---|---|---|
| Histoire | 25 | une à la fois, dans l'ordre du fichier (chapitre 3 « Le Capitaine des brumes » ajouté le 07/12/2026) |
| Bâtiments | 301 | une par niveau (1 à 30) de chaque bâtiment (la Taverne : 1) ; on voit les niveaux atteints et le suivant |
| Défis | 88 | selon le niveau d'Hôtel de Ville (`min_townhall`) et/ou une autre quête (`after`) |

Le 07/12/2026, 74 quêtes ont été ajoutées autour de la Forge, de l'équipement,
des duels, du boss, des paliers PvE 3 à 9, des flottes, des amis et du calendrier.
Elles donnent surtout des objets : bourses de perles de corail (`pearls_10` à
`pearls_200`), coffres d'équipement (`chest_eq_common` à `chest_eq_legendary`,
une pièce au hasard de la rareté), accélérateurs, tickets. Ce sont pour
l'instant les seules sources de perles et de pièces hors menu F1.

## Où ça se règle

Tout est dans `server/configs/quests.json` (relancer le serveur après une modification) :

- `building_quests` : la règle des quêtes Bâtiments. Chaque niveau rapporte
  `early_refund` (60 %) de son coût jusqu'au niveau `early_max_level` (5, aussi
  pour l'Hôtel de Ville avec `townhall_early_max_level`), puis `late_refund` (15 %),
  plus `speedup_rate` (10 %) du chrono du niveau en accélérateurs de construction
  (voir `docs/items.md`). Si tu changes les coûts ou les chronos dans
  `buildings.json`, les récompenses suivent toutes seules.
- `quests` : les quêtes Histoire et Défis, avec leur texte, leur fiche « Guide »
  (`tutorial`), leur objectif et leur récompense (`wood`, `stone`, `gold`, `rum`, `tickets`,
  et `items` : `[{"item": "speed_1h", "qty": 1}]`).

- `crate_bonus_rate` (0.5) : en plus de sa récompense, chaque quête donne des
  caisses de ressources dans le Sac valant cette part de son bois, sa pierre, son or
  et son rhum (arrondi à la caisse de 100 au-dessus). Les caisses s'ouvrent quand on
  veut, donc elles ne sont jamais bloquées par un entrepôt plein. Les quêtes
  réclamées avant l'arrivée des caisses les reçoivent au démarrage du serveur
  (colonne `crates_granted` de `player_quest_claims`, une seule fois par quête).
  Attention : changer ce taux ne redonne rien aux quêtes déjà réclamées.

Types d'objectifs possibles : `building_level`, `buildings_level` (liste ou `["all"]`),
`buildings_built`, `tech_count`, `tech`, `ships_owned` (avec `ship_type` en option),
`fleet_size`, `ship_crewed`, `militia_all_types`, `captains_owned`, `captain_rarity`,
`captain_stars`, `pve_wins` (avec `tier` en option), `counter`, `guild`,
et depuis le 07/12/2026 : `equipped_count` (pièces portées au total),
`captain_equipped_full` (pièces portées par un même capitaine), `equipment_rarity`
(une pièce de cette rareté ou mieux, Sac ou portée), `boss_attacks`, `boss_pct`
(`level` = % de PV retirés sur un boss que le joueur a attaqué), `fleets_unlocked`,
`friends`.
Les compteurs (`counter`) : `captain_pulls`, `militia_recruited`, `fleets_sent`,
`fleets_stationed`, `chat_messages`, `harvested`, `speedups_used` (colonnes
`quest_*` de `players`), et dans la table `player_counters` : `forge_fusions`,
`forge_successes`, `forge_epic_plus`, `duels_won` (PvE et boss), `heal_speedups`,
`boosts_used`, `rum_loads`, `flagship_changes`, `calendar_weeks` (case 7 prise),
`login_days` (cases du calendrier prises), `max_fleets_at_sea` (record, relevé à
chaque ouverture du journal). Un compteur commence à zéro le jour de sa mise en
ligne : ce qui a été fait avant ne compte pas.

**Attention** : ne change pas l'`id` d'une quête déjà en ligne, sinon les joueurs
pourraient la réclamer une deuxième fois.

## Comment ça marche

- L'avancement est recalculé à partir de l'état réel du joueur (bâtiments,
  recherches, navires, capitaines, victoires PvE…) : une quête ne peut pas être « ratée ».
  Seuls les événements ci-dessus sont comptés à part (colonnes `quest_*` de `players`
  et table `player_counters`, voir `server/internal/counters`).
- `GET /quests` donne les quêtes proposées ; `POST /quests/claim` avec `{"id": "..."}`
  ou `{"all": true}` donne la récompense. Une quête réclamée est notée dans
  `player_quest_claims` (une seule fois par joueur).
- Si la récompense ne tient pas dans l'entrepôt, le serveur refuse au lieu de la perdre.
- Les joueurs déjà avancés peuvent réclamer les quêtes qu'ils ont déjà remplies.

## Quêtes du jour et de la semaine (07/12/2026)

Onglets « Du jour » et « Semaine » du journal. Réglages : `server/configs/daily_quests.json`.

- Chaque jour à minuit (heure de Paris), `daily_count` (6) quêtes sont tirées dans
  `pool` (20 quêtes, filtrées par `min_townhall`, jamais deux sur le même compteur),
  plus la quête de connexion `login` (10 points), toujours offerte. Le tirage est fait
  à la première ouverture du jour et ne change plus (table `player_daily_picks`).
- Une quête du jour terminée donne ses points tout de suite (20). Les points ouvrent
  5 coffres d'activité (20, 40, 60, 80, 100 points), dont le contenu est une table de
  `items.json` (`activity_20` à `activity_100`) qui suit l'Hôtel de Ville.
- 5 quêtes de la semaine (lundi -> dimanche) se réclament (bouton Réclamer).
  `activity_points` = total des points d'activité de la semaine. `pass_xp` servira
  au pass de combat.
- Les événements sont comptés par jour et par semaine dans `player_period_counters`
  (hook du paquet `counters`). Compteurs utilisables : ceux des quêtes, plus
  `pve_wins`, `boss_attacks`, `builds_started`, `research_started`, `ships_started`,
  `equips`. La récolte (`harvested`) se mesure depuis la première ouverture du jour.
- Routes : `GET /daily-quests`, `POST /daily-quests/claim` avec `{"chest": 40}` ou
  `{"weekly": "w_pve_25"}`.
