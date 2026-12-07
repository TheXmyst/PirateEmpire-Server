# Le Sac : objets, accélérateurs et coffres

Le Sac (bouton « Sac » de la barre du bas) garde les objets du joueur. Ils
viennent des quêtes, des coffres et (plus tard) des quêtes du jour, du PvE et
de la boutique.

## Le catalogue : `server/configs/items.json`

Relancer le serveur après une modification. Le serveur refuse de démarrer si
le fichier a une erreur (catégorie inconnue, table de butin manquante, objet
de butin qui n'existe pas, identifiant en double).

| Catégorie | Ce que fait l'objet | S'utilise |
|---|---|---|
| `speedup` | retire `seconds` à un chrono. `scope` : `any` (tout), `building` (constructions), `research` (recherches), `ship` (navires au Chantier naval), `heal` (capitaines blessés). `retired: true` = marche encore mais n'est plus distribué | sur un chrono, bouton « Accélérer » (ou « Soigner » à l'Infirmerie) |
| `resource` | ajoute `amount` de `resource` à l'île | depuis le Sac, « Utiliser » ou « Tout » |
| `chest` | tire le contenu de la table `loot` | depuis le Sac, « Ouvrir » |
| `shield` | protège l'île `seconds` de plus | depuis le Sac |
| `summon_ticket` | invocation garantie (`rarity`) | à la Taverne |
| `production_boost` | +`boost.percent` % de production pendant `boost.seconds` sur un bâtiment de production | depuis le Sac (choix du bâtiment) ou bouton « Booster » de la fenêtre du bâtiment |

`sort` donne l'ordre d'affichage. **Ne change jamais l'`id` d'un objet déjà
distribué** : les joueurs le perdraient.

### Tables de butin (`loot_tables`)

Chaque table a des tranches par niveau d'Hôtel de Ville : la première dont
`max_townhall` est supérieur ou égal au niveau du joueur est utilisée. Une
tranche a un contenu fixe (`grants`) et, en option, `picks` tirages pondérés
dans `random` (`weight`). Une ligne s'écrit `{"item": id, "qty": n}` ou
`{"res": "wood|stone|gold|rum|tickets", "qty": n}`.

### Fin gratuite

`free_finish_seconds` (300 = 5 min) : sous ce temps restant, un chrono se
termine gratuitement (bouton « Gratuit »). C'est le standard du genre : les
tout premiers chronos (quelques secondes à quelques minutes) ne bloquent pas.

## Accélérer un chrono

`POST /timers/speedup` avec `kind` = `building`, `research`, `ship`,
`militia` ou `heal`, et `id` (bâtiment, navire ou capitaine blessé) :

- `{"free": true}` : fin gratuite, refusée au-dessus du seuil ;
- `{"auto": true}` : le serveur choisit les accélérateurs (c'est ce que fait le
  bouton « Accélérer ») : d'abord les spécialisés (construction, recherche,
  navire ou soin),
  du plus long au plus court, puis les universels, sans gâcher plus que le
  plus petit objet qui couvre le reste. Le temps sous le seuil gratuit n'est
  pas compté. S'il n'y a pas assez d'objets, tout ce qui sert est utilisé ;
- `{"items": {"speed_1h": 2}}` : objets choisis par le joueur (pour un futur
  écran de choix).

Le chrono terminé est mis juste avant « maintenant » ; le moteur termine le
bâtiment à son prochain tour (moins d'une seconde).

### Les familles d'accélérateurs (07/12/2026)

Les universels (`speed_1min` à `speed_24h`) marchent sur tous les chronos, y
compris le soin. À côté, quatre familles spécifiques, toutes en 5 min, 10 min,
30 min, 1 h, 2 h et 5 h : `speed_build_*` (construction), `speed_research_*`
(recherche), `speed_ship_*` (Chantier naval) et `speed_heal_*` (soin). Les
anciens `speed_build_8h` et `speed_research_8h` restent utilisables mais sont
marqués `retired` : les quêtes ne les donnent plus. Dans le Sac, chaque famille
a son icône et sa couleur (marteau orange, livre bleu, ancre turquoise, croix
rose ; horloge dorée pour les universels).

Soin : la blessure d'un capitaine (`injured_until`) est un chrono comme les
autres. L'Infirmerie a un bouton « Soigner » par blessé, et les blessés
apparaissent dans le panneau « En cours ».

## Utiliser un objet

`POST /items/use` avec `{"item_id": "...", "qty": n}`. Si les ressources ne
tiennent pas dans l'entrepôt, le serveur refuse et l'objet reste dans le Sac
(rien n'est perdu). `GET /inventory` renvoie le Sac.

### Boosts de production

`boost_prod_24h` et `boost_prod_48h` : +50 % sur la production de base d'une
Scierie, d'une Carrière, d'une Mine d'Or ou d'une Distillerie (niveau 1 ou
plus), en plus des bonus des technologies. `POST /items/use` avec
`building_id`. Un boost sur un bâtiment déjà boosté **ajoute du temps** (le
pourcentage reste le plus haut des deux). Le boost continue pendant une
amélioration. La fin est gardée sur le bâtiment (`boost_until`,
`boost_percent`) et affichée sur sa plaque (« +50 % · 23 h »). Ils se vendent
dans l'onglet Ressources de la boutique (voir `boutique.md`).

## D'où viennent les objets (lot 1)

- **Coffre de bienvenue** (à l'inscription, et après une remise à zéro) :
  6 000 bois, pierre et or, 5 accélérateurs construction 5 min, 2 x 15 min et
  1 x 1 h. Le tutoriel (lot 2) le donnera à la bonne étape.
- **Quêtes Bâtiments** : 10 % du chrono du niveau en accélérateurs de
  construction (`speedup_rate` dans `quests.json`), arrondis aux objets
  5 h / 2 h / 1 h / 30 min / 10 min / 5 min ; un reste de moins de 5 min donne un objet de 5 min.
- Les quêtes Histoire et Défis peuvent aussi donner des objets (`items` dans
  la récompense).

## Côté code

- `server/internal/economy/items.go` : catalogue, butin, planification des accélérateurs.
- `server/internal/api/handlers_items.go` : `/inventory`, `/items/use`, `/timers/speedup`.
- Table `player_items` (joueur, objet, quantité).
- Client : `client/internal/game/inventory_ui.go` (Sac, boutons des chronos),
  `client/internal/client/api_items.go`.

## Donner des objets (admin)

Menu F1 → « Donner des objets » (admins seulement, marche aussi sur le
serveur en ligne sans `DEV_ROUTES_ENABLED`). Pseudo vide = pour soi.
`GET /admin/items` renvoie le catalogue (avec `tickets` pour les tickets de
recrutement), `POST /admin/give-items` `{"username", "item_id", "qty"}`
(1 à 999) livre dans le Sac. Un autre joueur reçoit un message dans ses
Annonces.
