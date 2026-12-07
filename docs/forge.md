# Forge : fusion d'équipement

La Forge (bâtiment à un seul niveau comme la Taverne, HdV niveau 4) fusionne
**2 pièces identiques du Sac** contre des **perles de corail**.

| Rareté de départ | Rareté obtenue | Chance | Perles |
|---|---|---|---|
| Commun | Peu commun | 100 % | 10 |
| Peu commun | Rare | 90 % | 30 |
| Rare | Épique | 75 % | 90 |
| Épique | Légendaire | 15 % | 270 |

- Réussite : les 2 pièces sont consommées, le joueur reçoit une pièce **au
  hasard du même emplacement**, à la rareté au-dessus.
- Échec : seules les perles sont perdues, les 2 pièces restent dans le Sac.
- Les pièces portées par un capitaine ne comptent pas.
- Une pièce légendaire ne se fusionne plus.

Réglages : `server/configs/forge.json` (bâtiment, niveau minimum, chances et
coûts). Catalogue : les 100 pièces `eq_*` de `server/configs/items.json`
(6 communes, 5 peu communes, 4 rares, 3 épiques, 2 légendaires par
emplacement ; même force totale par rareté, multiplicateurs
1 / 1,5 / 2 / 2,75 / 3,5).

Perles de corail : ressource d'île `coral_pearl` (pas de plafond de stockage,
pas pillable). Pour tester : menu dev F1, bouton « +100 perles de corail »
(`POST /dev/grant-pearls`).

Routes : `GET /forge` (niveau, perles, règles), `POST /forge/fuse`
(`{"item_id": "..."}`).

Le bâtiment est un carré rouge en attendant son sprite.
