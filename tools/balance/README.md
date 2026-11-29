# Outils d'équilibrage

- `generate_buildings.py` : génère les tables de niveaux (coût + chrono) de
  `server/configs/buildings.json`. À lancer depuis la racine du dépôt.
- `sim_progression.py` : simulation d'un joueur actif (4 sessions par jour),
  minute par minute, avec les files de construction, la fin gratuite, les
  quêtes et les accélérateurs.
- `sim_dump.py` : compare l'ancienne config et le réglage retenu (variable
  `NEW`) et affiche la frise des niveaux d'HdV et ce qui bloque le joueur.

Voir `docs/progression.md`.
