#!/usr/bin/env bash
# À lancer UNE SEULE FOIS sur le VPS (en root) pour pouvoir compiler l'appli
# Android de SeaDogs. Ensuite, ./deploy/update.sh compile l'APK tout seul.
#
#   sudo ./deploy/setup_android.sh
#
# Ce script :
#   1. installe Java 17 et les outils Android de Google (SDK + NDK, ~3 Go)
#      dans /opt/android-sdk ;
#   2. crée la clé de signature de l'appli dans /etc/seadogs/ (une seule
#      fois : si elle existe déjà, on n'y touche pas).
#
# LA CLÉ EST PRÉCIEUSE : Android n'accepte une mise à jour que si elle est
# signée avec la même clé que l'appli installée. Si elle est perdue, plus
# aucune mise à jour ne passe : tous les joueurs devraient désinstaller et
# réinstaller. Garde une copie des deux fichiers affichés à la fin.
set -euo pipefail

SDK=/opt/android-sdk
# Outils en ligne de commande de Google et versions utilisées par l'appli.
CMDLINE_ZIP=commandlinetools-linux-11076708_latest.zip
PLATFORM="platforms;android-34"
BUILD_TOOLS="build-tools;34.0.0"
NDK="ndk;26.3.11579264"

KEY_DIR=/etc/seadogs
KEYSTORE="$KEY_DIR/android.keystore"
KEY_ENV="$KEY_DIR/android.env"

if [ "$(id -u)" != 0 ]; then
	echo "Lance ce script en root : sudo $0" >&2
	exit 1
fi

echo "1/3 Java 17..."
apt-get update -q
apt-get install -y -q openjdk-17-jdk-headless unzip curl

echo "2/3 Outils Android (SDK + NDK), quelques minutes..."
if [ ! -x "$SDK/cmdline-tools/latest/bin/sdkmanager" ]; then
	tmp="$(mktemp -d)"
	curl -fsSL -o "$tmp/tools.zip" "https://dl.google.com/android/repository/$CMDLINE_ZIP"
	unzip -q "$tmp/tools.zip" -d "$tmp"
	mkdir -p "$SDK/cmdline-tools"
	rm -rf "$SDK/cmdline-tools/latest"
	mv "$tmp/cmdline-tools" "$SDK/cmdline-tools/latest"
	rm -rf "$tmp"
fi
SDKMANAGER="$SDK/cmdline-tools/latest/bin/sdkmanager"
yes | "$SDKMANAGER" --sdk_root="$SDK" --licenses > /dev/null || true
"$SDKMANAGER" --sdk_root="$SDK" --install "$PLATFORM" "$BUILD_TOOLS" "$NDK" > /dev/null

echo "3/3 Clé de signature de l'appli..."
mkdir -p "$KEY_DIR"
if [ -f "$KEYSTORE" ]; then
	echo "La clé existe déjà ($KEYSTORE) : on la garde."
else
	PASS="$(head -c 24 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c 24)"
	keytool -genkeypair -noprompt -keystore "$KEYSTORE" -storetype PKCS12 \
		-storepass "$PASS" -keypass "$PASS" -alias seadogs \
		-keyalg RSA -keysize 4096 -validity 36500 -dname "CN=SeaDogs, O=SeaDogs"
	cat > "$KEY_ENV" <<ENV
# Clé de signature de l'appli Android SeaDogs (créée par setup_android.sh).
# À GARDER PRÉCIEUSEMENT avec android.keystore : sans elles, plus de mises à jour.
ANDROID_HOME=$SDK
SEADOGS_KEYSTORE=$KEYSTORE
SEADOGS_KEYSTORE_PASSWORD=$PASS
SEADOGS_KEY_ALIAS=seadogs
ENV
	chmod 600 "$KEYSTORE" "$KEY_ENV"
fi

echo
echo "Terminé ! Le prochain ./deploy/update.sh compilera aussi l'appli Android."
echo
echo "IMPORTANT : fais une copie de sauvegarde de ces deux fichiers sur ton PC :"
echo "   $KEYSTORE"
echo "   $KEY_ENV"
echo "Par exemple, depuis ton PC (PowerShell) :"
echo "   scp root@<ip-du-vps>:$KEYSTORE root@<ip-du-vps>:$KEY_ENV ."
