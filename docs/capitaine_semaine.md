# Capitaine de la semaine (13/12/2026)

Chaque lundi à 0 h (heure de Paris), un nouveau capitaine est mis en avant
(rotation sans répétition sur les 40, `configs/captain_ascension.json`, section
`weekly`). Code : `server/internal/economy/captain_ascension.go`.

## Bannière en jeu

- S'ouvre toute seule à la **première connexion du jour** (minuit, heure de
  Paris), même en changeant d'appareil : le serveur le retient
  (`GET /ascension` → `show_popup`, `POST /ascension/popup-seen`, table
  `player_period_claims`, `claim_id = week_captain_popup`).
- Passe avant le calendrier de connexion de la Boutique, et attend la fin du
  tutoriel.
- Bouton rond avec son portrait à droite de la Boutique pour la rouvrir.
- « Voir le capitaine » ouvre Capitaines › Améliorer.
- Client : `client/internal/game/week_captain_ui.go`.

## Image en pied

`client/internal/game/resources/assets/captains/full/<template_id>.png` :
PNG détouré, personnage en pied, environ 720 × 960 (la bannière le fait
dépasser du cadre par le haut). Sans image, la bannière montre le portrait
carré. Pour en ajouter une : déposer le fichier, rien d'autre à changer.

## Événement « Capitaine de la semaine » (menu Événements)

Depuis le 13/12/2026, les fragments du capitaine de la semaine ne sont plus
dans les quêtes de la semaine : ils tombent sur les élites (10 %) et dans
l'événement du menu **Événements** (bouton rond à droite de la Boutique).

Réglages : `server/configs/week_event.json`. Code serveur :
`economy/week_event.go` (tirage), `api/handlers_week_event.go`
(`GET /week-event`, `POST /week-event/claim`), compteurs « avec le
capitaine » dans `engine/week_event_counters.go`. Client : `game/events_ui.go`.

- Une réserve d'objectifs ; chaque lundi, `daily_picks` (3) objectifs « tous les
  jours » (X jours différents, 15-20 fragments : ce sont eux qui rapportent le
  plus) et `other_picks` (5) autres (5-10 fragments) sont tirés, les mêmes pour
  tout le monde (graine = date du lundi), jamais deux sur le même compteur.
- « Avec <capitaine> » = le capitaine commande un navire de la flotte. Un
  joueur qui ne l'a pas encore voit l'objectif de secours (`fallback_*`).
- La connexion du jour (`event_login`) est comptée quand le jeu lit
  `GET /week-event` (fait tout seul dès la connexion, puis toutes les 5 min).
- Barre « Objectifs accomplis n/8 » : à 8/8, le coffre `complete_bonus`
  (60 fragments + 10 Larmes de Kraken). Environ 150 fragments pour une
  semaine complète.
- Chaque récompense se prend une fois par semaine
  (`player_period_claims`, `event:<id>` / `event:bonus`).

## Annonce du lundi (appli Android)

Le lundi entre 10 h et midi (Paris), une notification « Nouveau capitaine de la
semaine » à chaque joueur qui a gardé le réglage « rappel du jour » et qui
n'est pas en jeu. Une seule par semaine (`push_settings.last_week_captain_day`).
Code : `server/internal/push/push.go`, `sendWeekCaptainAnnounces`.

## Noms des capitaines

Depuis le 13/12/2026, les 40 capitaines s'appellent « Prénom « Surnom » »
(`server/internal/economy/gacha.go`). Au démarrage, le serveur recopie le nom
du modèle sur les capitaines déjà recrutés (`economy.SyncCaptainNames`).

## Habillage de la bannière (13/12)

La bannière reprend la maquette dessinée par Kevin. Les 32 pièces de sa planche (cadre, crâne, rubans, plaques, fonds, boutons, coffre, corail…) sont dans `client/internal/game/resources/ui/week_banner/`. Elles sont posées dans le repère de la maquette (1 868 x 842), puis la bannière entière est réduite d'un bloc à la taille de l'écran : même mise en page sur PC et téléphone. Le capitaine, son nom, sa rareté, son talent, les fragments et les dates restent dessinés par le code.
