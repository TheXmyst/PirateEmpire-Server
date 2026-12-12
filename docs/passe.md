# Passe de combat

Onglet « Passe de combat » de la Boutique (07/12/2026).

## Saisons

- Une saison dure `season_days` jours (28). Les saisons sont calées sur les lundis à partir de `epoch` (2026-12-07), à l'heure de Paris.
- Les numéros se suivent : saison 1 du 07/12/2026 au 03/01/2027, saison 2 à partir du 04/01/2027, etc.
- À chaque nouvelle saison, l'XP et les prises repartent à zéro.

## XP

- L'XP vient des **points d'activité** des quêtes du jour : 10 pour la connexion et 20 par quête terminée. Elle vient aussi du `pass_xp` de chaque quête de la semaine **réclamée** (100), réglé dans `configs/daily_quests.json`.
- Elle n'est pas stockée : elle se recalcule depuis les tirages et les compteurs des jours de la saison, qui sont gardés 60 jours.
- Un palier coûte `tier_xp` (120). Après le palier 40, il y a un coffre bonus tous les `bonus.every` XP (300).

## Paliers : `server/configs/battle_pass.json`

- Chaque palier a une piste `free`, ouverte à tous, et une piste `premium`.
- La piste premium s'ouvre quand le passe premium est actif (`pass_premium_until`, pack `pass_s1` dans `shop.json`). Elle se rattrape : un joueur qui passe premium en cours de saison récupère aussi les paliers premium déjà franchis.
- Seuls les objets du Sac et les tickets sont acceptés.
- Les quantités sont provisoires et seront réajustées au lancement.

Les caisses de ressources du pass suivent la production de l'île
(11/12/2026) : x1 jusqu'à l'HdV 10, puis x1,15 par niveau d'HdV (x4 à
l'HdV 20), recomposées en caisses (`economy.ScaleResourceGrants`). Les
accélérateurs, coffres et tickets ne changent pas. La fenêtre du pass
affiche déjà les quantités du joueur.

## Routes

- `GET /battle-pass` renvoie la saison, l'XP, le palier, la liste des paliers, ce qui est déjà pris et le nombre de récompenses à prendre.
- `POST /battle-pass/claim` prend tout ce qui est disponible : paliers gratuits, paliers premium si le passe est actif, et coffres bonus.
- Chaque prise est rangée dans `player_period_claims`, période `s:<saison>`, avec un identifiant `free:N`, `premium:N` ou `bonus:K`. Comme chaque prise est unique, un double clic ne donne rien de plus.
