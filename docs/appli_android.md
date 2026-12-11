# Appli Android de SeaDogs

L'appli Android est le **même jeu** que sur PC et dans le navigateur (même code
Go dans `client/`), compilé directement pour Android avec l'outil officiel
d'Ebiten (`ebitenmobile`). Le jeu parle directement à la carte graphique du
téléphone, sans navigateur : c'est plus fluide, et rien n'est téléchargé au
lancement.

## Pour les joueurs

1. Sur le téléphone, ouvrir https://seadogs.duckdns.org/download/SeaDogs.apk
   (ou le bouton « Installer l'appli Android » qui apparaît pendant le
   chargement de /play sur un téléphone Android).
2. Android demande une fois d'autoriser le navigateur à « installer des
   applis inconnues » : c'est normal pour une appli hors Play Store.
3. L'appli SeaDogs apparaît avec son icône. Même compte que sur PC.

### Mises à jour

À chaque lancement, **avant l'écran de connexion**, l'appli demande au serveur
s'il y a une nouvelle version. Si oui : fenêtre « Mise à jour disponible »,
bouton « Installer », téléchargement avec barre de progression, puis Android
affiche « Mettre à jour cette appli ? » : un appui et c'est fait (les données
du joueur sont conservées).

La première fois, Android demande d'autoriser **SeaDogs** à installer des
applis : l'appli ouvre directement le bon réglage, il suffit d'activer puis
de revenir et d'appuyer sur « Réessayer ».

Hors Play Store, Android impose toujours cet appui de confirmation : aucune
appli ne peut se remplacer toute seule en silence.

## Sur le VPS

### Une seule fois

```bash
cd /root/PirateEmpire-Server && git pull && sudo ./deploy/setup_android.sh
```

Le script installe Java 17 et les outils Android (dans `/opt/android-sdk`,
~3 Go) et crée la **clé de signature** dans `/etc/seadogs/android.keystore`
(+ son mot de passe dans `/etc/seadogs/android.env`).

**Garde une copie de ces deux fichiers sur ton PC.** Android n'accepte une
mise à jour que si elle est signée avec la même clé. Clé perdue = plus aucune
mise à jour possible (tous les joueurs devraient désinstaller/réinstaller).
Ils ne vont jamais sur GitHub.

### Ensuite

Rien ne change : `./deploy/update.sh` compile aussi l'APK et le publie
(`/opt/seadogs/download/SeaDogs.apk` + `version-android.json`). Comme pour le
.exe, l'APK n'est recompilé que si `client/` a changé. Si la compilation
Android échoue, le reste de la mise à jour continue (les joueurs gardent
l'ancienne appli) et un message « ATTENTION » s'affiche.

## Pour développer

- `client/mobile/` : le point d'entrée Android (fonctions appelées par le Java).
- `client/android/` : la petite appli Java (une seule activité) qui affiche le
  jeu, la barre de saisie du clavier et ouvre l'installeur des mises à jour.
- `client/internal/game/android_host.go` : clavier du téléphone, bouton retour.
- `client/internal/game/updater_android.go` : mises à jour.
- `client/android/build.sh` : compile l'APK (il faut Go, Java 17, SDK + NDK).
- Sur GitHub, chaque push qui touche `client/` compile un APK de test
  (onglet Actions > « Appli Android » > Artifacts). Il est signé avec une clé
  de test : il s'installe, mais ne reçoit pas les mises à jour du VPS. Pour
  passer ensuite à la vraie version, désinstaller l'APK de test d'abord.
