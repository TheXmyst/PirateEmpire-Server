# Combat naval, usure et pillage (v2, 11/12/2026)

Refonte issue de l'audit économie/combat du 11/12/2026. Code :
`server/internal/economy/naval_combat.go`, `repair.go`, `balance.go`,
`tech_modifiers.go` ; branchement dans `server/internal/engine/`.

## Une seule source pour les navires

`server/configs/ships.json` porte tout : coût, chantier requis, PV, vitesse,
cale, et depuis la v2 `role`, `firepower`, `armor`, `evasion`,
`rum_per_hour` et `repair_share`. Le serveur enregistre ces stats au
chargement (`gamedata.RegisterShipStats`) ; le client les lit sur
`GET /ships/catalog` (chantier, rhum, réparation) et ne garde qu'une copie de
secours.

| Navire | PV | Puissance | Armure | Esquive | Vitesse | Cale | Rhum/h |
|---|---|---|---|---|---|---|---|
| Sloop | 100 | 14 | 0 % | 15 % | 1,2 | 1 500 | 20 |
| Brigantin | 250 | 27 | 5 % | 10 % | 1,0 | 2 500 | 35 |
| Frégate | 500 | 62 | 8 % | 10 % | 1,1 | 4 000 | 55 |
| Galion | 1 200 | 90 | 18 % | 3 % | 0,7 | 12 000 | 90 |
| Vaisseau de guerre | 3 000 | 240 | 20 % | 2 % | 0,6 | 27 000 | 150 |

## Une manche

Tous les navires tirent **en même temps** (fini le premier tireur qui gagne
93 % des combats à flottes égales). 12 manches au plus ; si personne n'est
coulé, gagne celui à qui il reste la plus grande part de coque.

Dégâts d'un tir :

```
puissance x équipage x moral x (1 + capitaine + duel + technos + unités)
          x RPS x aléa(0,9-1,1) x (1 - armure de la cible)
```

- **Équipage** (navires des joueurs) : 0,6 + 0,4 x remplissage de la
  milice. Un navire vide tire à 60 %, plein à 100 % (capacité : 50 matelots
  par rang de navire).
- **Moral** : bonus d'attaque seulement, 0,5 % par point d'écart, 25 % au
  plus (avant : bonus en attaque ET en défense, jusqu'à x1,96).
- **Bonus d'engagement** (capitaine + duel + technos) plafonné à 40 %.
- **RPS** : guerriers > canonniers > archers > guerriers, x1,15 / x0,85. Un
  type ne compte que s'il fait au moins la moitié de la milice.
  Technos `triangle_bonus` (avantage plus fort) et `triangle_malus`
  (désavantage réduit).
- **Précision** : chance de toucher = 1 - esquive + 0,1 x (vitesse du tireur
  - vitesse de la cible), entre 50 et 100 %.
- Technos Combat branchées : `crew_damage` (dégâts), `crew_hp` (PV en plus),
  `crew_loss_reduce` (part de la milice gardée après une défaite).

## Usure et réparation

- La coque n'est plus remise à neuf après un combat : les PV restants sont
  gardés (au moins 10 % pour un navire qui survit).
- Au port, la coque se répare seule de 1 % par minute.
- Réparation immédiate payante : bouton « Réparer » du menu Flotte
  (`POST /ships/repair`, premier clic = devis, second = paiement). Coût =
  coût du navire x `repair_share` (15 %) x part de coque perdue, réparti selon
  `repair_cost_factor` (bois 1, pierre 0,5, or 0,5). Technos de réparation
  appliquées.

## Rhum

Chaque type de navire boit sa propre ration (`rum_per_hour`), au lieu de
72/h pour tous. La fenêtre « Rhum à bord » et le menu Flotte l'affichent.

## Pillage PvP

- Taux normal 25 %, réduit de 20 % par niveau d'HdV d'écart au-delà de 2
  quand on attaque plus petit que soi, jamais sous 20 % du taux normal.
- Réserve protégée = max(2 000 x HdV, 8 h de production de l'île).
- La vue mer affiche « butin X % » sur les îles où le taux est réduit.
- L'ancienne attaque instantanée `POST /pvp/attack` (jamais utilisée par le
  client) répond 410 : seul le vrai trajet en mer compte.

## Navigation

`speed` et `travel` (technos) accélèrent les flottes :
(1 + speed) / (1 - min(0,5, travel)). Vent favorable et contre-vent
passent par `TechModifiers.ApplyWind`.

## Combat animé (12/12/2026)

Avant la fenêtre de résultat, le client rejoue le combat (`client/internal/game/combat_anim.go`) :
les flottes entrent et se mettent flanc contre flanc (2 s), puis chaque manche de `CombatResult.Rounds`
devient une bordée (~1,1 s) : flammes et fumée au canon, boulet, impact (feu, éclats, fumée noire) ou
gerbe d'eau si `missed`. Les dégâts appliqués sont `damage_taken` ; un navire coule quand `target_destroyed`.

- Le serveur envoie `ships` (id, camp `a`/`b`, type, nom, coque de départ et max) et, pour une élite,
  `enemy_sprite` (megalodon, leviathan, kraken : la créature remplace ses navires, une seule barre).
- Boss : un seul grand navire, sa barre = PV communs de l'événement (`boss.hp`), il ne tire pas.
- Défense (rapport miroir dans la messagerie) : les camps de `ships` sont inversés.
- Boutons « Passer » (ou Échap/Espace) et « x2 ». Réglages : « Animer les combats » (Oui/Non) ;
  en qualité Économie, moins de particules et pas de brume.
- Le résultat s'affiche sur la bannière de Kevin (`resources/ui/combat_banner.png`,
  `result_banner_ui.go`) : Revoir (rejoue l'animation), Rapport (ancienne fenêtre détaillée), Fermer.
