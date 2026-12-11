#!/usr/bin/env bash
# Met à jour le serveur SeaDogs sur le VPS : récupère le code, recompile,
# redémarre. À lancer en root depuis le dossier du dépôt cloné :
#   sudo ./deploy/update.sh
set -euo pipefail

# Tout est dans une fonction : bash lit ainsi le script en entier avant de
# commencer, et "git pull" peut le modifier sans risque pendant qu'il tourne.
main() {
	REPO_DIR="$(cd "$(dirname "$0")/.." && pwd)"
	APP_DIR=/opt/seadogs

	cd "$REPO_DIR"
	git pull --ff-only

	echo "Compilation..."
	(cd server && CGO_ENABLED=1 go build -o "$REPO_DIR/seadogs-server.new" ./cmd)
	(cd server && CGO_ENABLED=1 go build -o "$REPO_DIR/admin_tool.new" ./cmd/admin_tool)

	echo "Compilation de la version navigateur (/play)..."
	rm -rf "$REPO_DIR/web.new"
	./client/web/build.sh "$REPO_DIR/web.new"

	echo "Compilation du client PC Windows (/download)..."
	# La version = dernier commit qui touche client/ : le .exe ne change (et les
	# joueurs ne téléchargent) que si le jeu lui-même a changé.
	CLIENT_VERSION="$(git log -1 --format=%h -- client)"
	rm -rf "$REPO_DIR/download.new"
	mkdir -p "$REPO_DIR/download.new"
	(cd client && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
		-ldflags "-s -w -H windowsgui -X github.com/TheXmyst/Sea-Dogs/client/internal/game.ClientVersion=$CLIENT_VERSION" \
		-o "$REPO_DIR/download.new/SeaDogs.exe" ./cmd)
	EXE_SHA="$(sha256sum "$REPO_DIR/download.new/SeaDogs.exe" | cut -d' ' -f1)"
	printf '{"version":"%s","file":"SeaDogs.exe","sha256":"%s"}\n' "$CLIENT_VERSION" "$EXE_SHA" > "$REPO_DIR/download.new/version.json"

	echo "Compilation de l'appli Android (/download/SeaDogs.apk)..."
	# Seulement si deploy/setup_android.sh a été lancé une fois (outils + clé).
	ANDROID_ENV=/etc/seadogs/android.env
	OLD_DL="$APP_DIR/download"
	if [ ! -f "$ANDROID_ENV" ]; then
		echo "  (pas encore installée sur ce serveur : lance une fois ./deploy/setup_android.sh)"
	elif [ -f "$OLD_DL/SeaDogs.apk" ] && grep -q "\"version\":\"$CLIENT_VERSION\"" "$OLD_DL/version-android.json" 2>/dev/null; then
		echo "  Jeu inchangé : on garde l'APK actuel."
		cp "$OLD_DL/SeaDogs.apk" "$OLD_DL/version-android.json" "$REPO_DIR/download.new/"
	elif (set -a; . "$ANDROID_ENV"; set +a; CLIENT_VERSION="$CLIENT_VERSION" ./client/android/build.sh "$REPO_DIR/download.new"); then
		APK_SHA="$(sha256sum "$REPO_DIR/download.new/SeaDogs.apk" | cut -d' ' -f1)"
		printf '{"version":"%s","file":"SeaDogs.apk","sha256":"%s"}\n' "$CLIENT_VERSION" "$APK_SHA" > "$REPO_DIR/download.new/version-android.json"
	else
		# Un souci côté Android ne doit pas bloquer la mise à jour du serveur.
		echo "  ATTENTION : l'APK n'a pas pu être compilé (voir le message au-dessus)."
		echo "  Le serveur est quand même mis à jour ; les joueurs gardent l'ancienne appli."
		if [ -f "$OLD_DL/SeaDogs.apk" ]; then
			cp "$OLD_DL/SeaDogs.apk" "$OLD_DL/version-android.json" "$REPO_DIR/download.new/" 2>/dev/null || true
		fi
	fi

	echo "Sauvegarde de la base avant mise à jour..."
	mkdir -p "$APP_DIR/backups"
	if [ -f "$APP_DIR/seadogs.db" ]; then
		sqlite3 "$APP_DIR/seadogs.db" ".backup '$APP_DIR/backups/seadogs-$(date +%Y%m%d-%H%M%S).db'"
	fi

	echo "Installation..."
	systemctl stop seadogs || true
	install -o seadogs -g seadogs -m 0755 "$REPO_DIR/seadogs-server.new" "$APP_DIR/seadogs-server"
	install -o seadogs -g seadogs -m 0755 "$REPO_DIR/admin_tool.new" "$APP_DIR/admin_tool"
	rm -f "$REPO_DIR/seadogs-server.new" "$REPO_DIR/admin_tool.new"
	rm -rf "$APP_DIR/web"
	mv "$REPO_DIR/web.new" "$APP_DIR/web"
	rm -rf "$APP_DIR/download"
	mv "$REPO_DIR/download.new" "$APP_DIR/download"
	rm -rf "$APP_DIR/configs"
	cp -r server/configs "$APP_DIR/configs"
	chown -R seadogs:seadogs "$APP_DIR"
	systemctl start seadogs

	echo "Terminé. Logs : journalctl -u seadogs -f"
}

main "$@"
