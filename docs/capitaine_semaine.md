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

## Quêtes de la semaine liées

Dans `configs/daily_quests.json` (`weekly`) :

| Quête | Compteur | Récompense |
|---|---|---|
| Bats 3 élites | `elite_wins` 3 | 10 fragments du capitaine de la semaine |
| Bats 10 élites | `elite_wins` 10 | 20 fragments + 10 Larmes de Kraken |
| Bats une Élite III | `elite3_wins` 1 | 20 fragments |

Récompense `{"res": "week_shards", "qty": N}` : fragments du capitaine de la
semaine **au moment où l'on réclame**. Compteurs ajoutés à la victoire contre
une élite (`engine/pvp_travel.go`).

## Annonce du lundi (appli Android)

Le lundi entre 10 h et midi (Paris), une notification « Nouveau capitaine de la
semaine » à chaque joueur qui a gardé le réglage « rappel du jour » et qui
n'est pas en jeu. Une seule par semaine (`push_settings.last_week_captain_day`).
Code : `server/internal/push/push.go`, `sendWeekCaptainAnnounces`.

## Noms des capitaines

Depuis le 13/12/2026, les 40 capitaines s'appellent « Prénom « Surnom » »
(`server/internal/economy/gacha.go`). Au démarrage, le serveur recopie le nom
du modèle sur les capitaines déjà recrutés (`economy.SyncCaptainNames`).
