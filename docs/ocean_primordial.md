# Mers et océan primordial

## Les mers

Les joueurs sont rangés dans des **mers** de 50 îles au maximum
(`server/internal/api/sea_slots.go`). Chaque mer a sa propre carte : les îles
sont entre -800 et +800, sur des emplacements fixes en nid d'abeille (220
d'écart). Un nouveau joueur prend un emplacement libre de la mer la plus
récente ; quand elle est pleine, une nouvelle mer s'ouvre.

## L'océan primordial

L'océan est une grande carte partagée par **toutes** les mers
(`server/internal/ocean/ocean.go`).

- Chaque mer a un **passage** au nord, en (0, -1000) sur sa carte.
- Dans l'océan, chaque mer a une **porte**. Les portes sont posées en spirale
  autour du centre, dans l'ordre de création des mers : ajouter une mer ne
  déplace jamais les portes existantes.
- `Fleet.Zone` dit où navigue une flotte : `""` = la mer de son île,
  `"ocean"` = l'océan. Les coordonnées des navires sont celles de cette zone.

### Passer d'une carte à l'autre

- `POST /fleets/gate {fleet_id}` : la flotte file vers le passage de sa zone
  (`GateTransit = true`). En l'atteignant, la boucle de jeu
  (`engine.passGate`) la fait réapparaître de l'autre côté, arrêtée.
- Une flotte rappelée depuis l'océan file d'abord vers la porte de sa mer,
  repasse, puis rentre à son île.
- Un joueur sous protection débutant ne peut pas entrer dans l'océan.

### Ce qu'on peut faire dans l'océan

- Voir les flottes des joueurs de toutes les mers (`GET /pvp/targets?zone=ocean`)
  et les intercepter (flotte contre flotte).
- Une interception n'est possible qu'entre flottes sur la même carte (même mer,
  ou toutes les deux dans l'océan) : `ocean.SameWaters`.
- Pas encore : spots de récolte, PvE, boss du jour dans l'océan, ni raids sur
  les îles des autres mers (étape 3).

`GET /ocean` renvoie le passage de la mer du joueur, la porte de sa mer et
toutes les portes (pour le dessin côté client, `client/internal/game/ocean_ui.go`).
