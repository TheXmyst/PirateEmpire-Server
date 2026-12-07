# Boutique, tickets garantis et récompenses de connexion

Le bouton rond avec un coffre (en haut, à droite des ressources) ouvre la
Boutique. Une pastille rouge s'allume quand la récompense du jour attend.

## Aucun paiement réel (pour l'instant)

Tous les boutons affichent `price_label` (« 1000 € »). Pour un joueur
normal, « 1000 € » et « Offrir » répondent « Le paiement n'est pas encore
disponible ». **Un admin** achète et offre gratuitement :

- « 1000 € » : le pack lui est donné (pratique pour tester) ;
- « Offrir » : le pack va au joueur choisi (pseudo tapé ou un de ses amis).
  Le joueur reçoit le contenu dans son Sac et un message « Un cadeau pour
  toi ! » dans l'onglet Annonces.

Chaque livraison est notée dans la table `shop_gifts` (qui, à qui, quel pack,
quand). Le serveur vérifie tout : un joueur ne peut rien obtenir en
trafiquant le client.

## Le catalogue : `server/configs/shop.json`

- `tabs` : les onglets (`daily` = le calendrier, à garder en premier) ;
- `packs` : `id`, `tab`, `name`, `description`, `icon` (sword, crown, crate,
  ticket, ticket_legendary, ticket_ultra, boost), `grants` (contenu), `vip_days`,
  `pass_days`, `preview` (lignes d'aperçu).

Un contenu ne peut contenir que des **objets du Sac** (`{"item": id, "qty": n}`)
et des **tickets** (`{"res": "tickets", "qty": n}`) : pas de ressources
directes, donc un cadeau n'est jamais bloqué par un entrepôt plein (on donne
des caisses). Le serveur refuse de démarrer si le fichier a une erreur.
**Ne change jamais l'`id` d'un pack déjà offert.**

VIP : couronne à côté du nom (carte du joueur, chat) et case bonus chaque jour
dans le calendrier (`vip_bonus`). Un 2e abonnement prolonge le premier.
Boosts de production 24 h et 48 h : onglet Ressources (voir `items.md`).
Passe de combat : `pass_premium_until` est enregistré ; les paliers à gagner
en jouant viendront plus tard.

## Récompenses de connexion : `server/configs/daily_rewards.json`

- Le calendrier va **du lundi au dimanche** (heure de Paris) et repart à zéro
  chaque lundi à minuit.
- Une case par jour : chaque connexion donne **la prochaine case pas encore
  prise**. Un jour manqué fait prendre un jour de retard : seul un joueur venu
  les 7 jours d'affilée atteint la case 7 (ticket légendaire garanti).
- Routes : `GET /daily-rewards`, `POST /daily-rewards/claim`.
- Colonnes joueur : `daily_reward_day` (cases prises cette semaine),
  `daily_reward_last_day` (dernier jour réclamé, AAAA-MM-JJ).
- **Contenu selon l'Hôtel de Ville** (07/12/2026) : chaque case a un champ
  `loot` qui pointe vers la table `login_day_N` de `server/configs/items.json`.
  Ces tables ont des tranches d'HdV (5, 10, 15, 20, 30) : caisses, accélérateurs,
  rhum et perles grandissent avec l'île. L'aperçu des cases montre ce que le
  joueur recevrait à son HdV actuel. `grants` reste possible en plus (fixe).
- **Carnet de bord du mois** (`monthly`) : chaque case prise compte un jour dans
  le mois (heure de Paris, compteur `calendar_days` de `player_period_counters`,
  période `m:AAAA-MM`). Paliers 7 / 14 / 21 / 28 jours, à réclamer une fois par
  mois (`POST /daily-rewards/month {"days":7}`, prise unique via
  `player_period_claims`, `month:7`). Repart à zéro le 1er du mois.

Le ticket quotidien automatique d'avant (1 ticket à la connexion) existe
toujours, en plus.

## Tickets garantis

Deux objets du Sac (catégorie `summon_ticket` de `items.json`) :
`ticket_legendary` et `ticket_ultra`. Ils s'utilisent à la Taverne (boutons
sous « Recruter ») ou depuis le Sac (« À la Taverne »), route
`POST /tavern/summon-guaranteed`. Un doublon donne des fragments comme un
tirage normal. Les compteurs de pitié des tirages normaux ne bougent pas.

## Côté code

- Serveur : `internal/economy/shop.go` (catalogues, semaine), 
  `internal/api/handlers_shop.go` (routes), tests `handlers_shop_test.go`.
- Client : `client/internal/game/shop_ui.go` (bouton, fenêtre, Offrir),
  `tavern_ui.go` (boutons garantis), `client/internal/client/api_shop.go`.
