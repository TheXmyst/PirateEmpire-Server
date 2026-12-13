# Événements PvE : le Capitaine des brumes (boss quotidien)

Réglages : `server/configs/events.json` (relancer le serveur après modification).
Code : `server/internal/events/`, combat : `server/internal/economy/boss_combat.go`.

## Déroulé

Depuis le 13/12/2026, le boss apparaît **deux fois par jour, à 12 h et à
20 h** (`start_times`), avec `attempts_per_player` attaques à chaque
apparition. Le menu Événements (client `game/events_ui.go`) montre la
prochaine apparition, les PV, les attaques restantes et les paliers.

- **11 h 45 / 19 h 45** (Paris) : annonce dans le chat de chaque mer.
- **12 h 00 / 20 h 00** : le boss apparaît à une position au hasard (dans `spawn_radius`
  autour du centre de la carte), pour `duration_minutes` (60). Si le serveur
  redémarre pendant une apparition (12 h-13 h, 20 h-21 h), le boss apparaît au
  démarrage (jusqu'à la fin du créneau). Un boss en cours est rechargé après un redémarrage.
- Les joueurs cliquent sur le boss en mer : la flotte active **navigue**
  jusqu'à lui (rhum consommé normalement) et l'attaque au contact.
  `attempts_per_player` (3) attaques par joueur. Les flottes déjà en route
  comptent : on ne peut pas en envoyer 4 d'un coup. Si le boss part avant
  l'arrivée, la flotte rentre et l'attaque n'est pas perdue.
- **Fin** : boss tué (tout de suite) ou heure écoulée. Chaque participant
  (au moins une attaque) reçoit dans son Sac la récompense du **palier atteint**
  (25 / 50 / 75 / 100 % des PV retirés, liste `tiers`) et un message dans
  Annonces avec le résultat et le **classement des dégâts** (top
  `leaderboard_size`, plus sa propre place). Pas de bonus du dernier coup.

## L'attaque

Le boss ne rend pas les coups. On rejoue les 10 manches du combat normal
(même formule de tir : type de navire, moral, capitaine, bonus contre les PNJ,
triangle d'équipage, aléa), seule la flotte du joueur tire. Aucune perte.

**Tournante d'équipage** (`crew_rotation`) : l'équipage du boss change chaque
jour (canonniers, archers, guerriers…). Le type qui le bat dans le triangle
fait +15 % de dégâts, le type battu −15 %. Le point faible du jour est affiché
en mer, dans la fenêtre d'attaque et dans le chat.

Ordres de grandeur (sans capitaine) : 3 sloops ≈ 300 par attaque, 3 frégates
≈ 1 300, 3 galions ≈ 3 500.

### Duel contre le capitaine du boss (07/12/2026)

Le boss a un capitaine légendaire niveau 80 avec 2 pièces (arme + collier),
réglé par `captain_rarity`, `captain_level` et `captain_gear` dans
`events.json` (`captain_level` à 0 = pas de duel). Chaque attaque commence par
le duel des capitaines : le gagner donne jusqu'à +25 % de dégâts. Le boss ne
rend pas les coups, donc perdre le duel ne coûte rien. Le rapport d'attaque
affiche le duel. Les PV du boss sont calculés avec la même simulation, duel
compris.

## PV du boss

`PV = facteur × somme(dégâts attendus de la meilleure flotte de chaque joueur
actif × attaques par joueur)`, au moins `hp.floor` (20 000).

- Joueur actif : vu dans les `active_days` (3) derniers jours
  (table `player_activities`, mise à jour par les requêtes du jeu).
- Facteur de départ 0,6. Boss tué en moins de 30 min → +0,1 le lendemain ;
  boss raté sous 70 % → −0,1. Toujours entre 0,4 et 1,0. Les boss lancés par
  un admin ne comptent pas.

## Admin (menu F1)

- « Faire apparaître le boss » (60 min), puis « Terminer le boss »
  (récompenses envoyées) et « Boss : PV à 1 000 » pour tester la fin.
- Routes : `GET /admin/event/boss`, `POST /admin/event/boss`
  `{"action":"spawn"|"end"|"set_hp","minutes":…,"hp":…}`.

## Tables

`event_instances` (une ligne par apparition : PV, facteur, équipage, état),
`event_attempts` (une ligne par attaque), `player_activities`.
Diagnostic prod : `journalctl -u seadogs | grep EVENTS`.

## Ajouter un événement

`configs/events.json` a une clé par événement (`world_boss` pour l'instant).
Le moteur appelle `events.Due` chaque seconde puis `events.Run` (en base, sous
le verrou du monde) : un nouvel événement ajoute ses actions là.
