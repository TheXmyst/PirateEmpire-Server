#!/usr/bin/env bash
# Compile l'appli Android de SeaDogs (APK).
#
#   ./client/android/build.sh                 -> client/android/dist/SeaDogs.apk
#   ./client/android/build.sh /un/dossier     -> /un/dossier/SeaDogs.apk
#
# Il faut : Go, Java 17, le SDK Android et le NDK (deploy/setup_android.sh
# installe tout sur le VPS). Variables utiles :
#   ANDROID_HOME (ou ANDROID_SDK_ROOT), ANDROID_NDK_HOME : outils Android ;
#   SEADOGS_KEYSTORE, SEADOGS_KEYSTORE_PASSWORD : clé de signature (sans elle,
#     l'APK est signé avec une clé de test : bien pour essayer, mais il ne
#     pourra pas être remplacé par les vraies mises à jour) ;
#   CLIENT_VERSION : version annoncée par /version (défaut : dernier commit
#     qui touche client/).
#   SEADOGS_TEST=1 : appli de test « SeaDogs Test », installée à côté de la
#     vraie, sans mise à jour automatique, avec le compteur d'images (FPS).
set -euo pipefail

ANDROID_DIR="$(cd "$(dirname "$0")" && pwd)"
CLIENT_DIR="$(cd "$ANDROID_DIR/.." && pwd)"
OUT="${1:-$ANDROID_DIR/dist}"
mkdir -p "$OUT"
OUT="$(cd "$OUT" && pwd)"

export ANDROID_HOME="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-/opt/android-sdk}}"
if [ -z "${ANDROID_NDK_HOME:-}" ] && [ -d "$ANDROID_HOME/ndk" ]; then
	ANDROID_NDK_HOME="$(ls -d "$ANDROID_HOME"/ndk/* | sort -V | tail -1)"
fi
export ANDROID_NDK_HOME

if [ "${SEADOGS_TEST:-}" = 1 ]; then
	CLIENT_VERSION=dev
fi
CLIENT_VERSION="${CLIENT_VERSION:-$(git -C "$CLIENT_DIR" log -1 --format=%h -- . 2>/dev/null || echo dev)}"
# Numéro qui ne fait que monter (Android refuse une « mise à jour » plus
# petite) : le nombre de commits qui touchent client/.
VERSION_CODE="$(git -C "$CLIENT_DIR" rev-list --count HEAD -- . 2>/dev/null || echo 1)"

echo "Compilation du jeu pour Android (version $CLIENT_VERSION, n° $VERSION_CODE)..."
# ebitenmobile : l'outil d'Ebiten qui transforme le jeu en bibliothèque
# Android (.aar). On le compile avec la même version d'Ebiten que le jeu, et
# avec la version de gomobile notée dans client/go.mod (celle qu'Ebiten
# choisit par défaut est trop vieille pour Go 1.25).
EBITEN_VERSION="$(cd "$CLIENT_DIR" && GOWORK=off go list -m -f '{{.Version}}' github.com/hajimehoshi/ebiten/v2)"
GOMOBILE_VERSION="$(cd "$CLIENT_DIR" && GOWORK=off go list -m -f '{{.Version}}' github.com/ebitengine/gomobile)"
GOBIN_DIR="$ANDROID_DIR/.gobin"
EBITENMOBILE="$GOBIN_DIR/ebitenmobile-$EBITEN_VERSION-$GOMOBILE_VERSION"
if [ ! -x "$EBITENMOBILE" ]; then
	TOOL_DIR="$(mktemp -d)"
	(
		cd "$TOOL_DIR"
		export GOWORK=off GOFLAGS=-mod=mod
		printf 'module ebitenmobiletool\n\ngo 1.25\n' > go.mod
		printf '//go:build tools\n\npackage tools\n\nimport _ "github.com/hajimehoshi/ebiten/v2/cmd/ebitenmobile"\n' > tools.go
		go get "github.com/hajimehoshi/ebiten/v2@$EBITEN_VERSION" "github.com/ebitengine/gomobile@$GOMOBILE_VERSION"
		mkdir -p "$GOBIN_DIR"
		go build -o "$EBITENMOBILE" github.com/hajimehoshi/ebiten/v2/cmd/ebitenmobile
	)
	rm -rf "$TOOL_DIR"
fi
mkdir -p "$ANDROID_DIR/app/libs"
# Seulement les téléphones 64 bits (arm64, tous les modèles récents) : les
# images et musiques sont collées dans le jeu, donc chaque type de processeur
# en plus doublerait la taille de l'APK.
(cd "$CLIENT_DIR" && GOWORK=off "$EBITENMOBILE" bind -target android/arm64 -androidapi 24 \
	-javapkg com.seadogs \
	-trimpath -ldflags "-s -w -X github.com/TheXmyst/Sea-Dogs/client/internal/game.ClientVersion=$CLIENT_VERSION" \
	-o "$ANDROID_DIR/app/libs/seadogs.aar" ./mobile)
rm -f "$ANDROID_DIR/app/libs/seadogs-sources.jar"

echo "Fabrication de l'APK..."
(cd "$ANDROID_DIR" && ./gradlew --no-daemon -q assembleRelease \
	-PseadogsVersionCode="$VERSION_CODE" -PseadogsVersionName="$CLIENT_VERSION")
cp "$ANDROID_DIR/app/build/outputs/apk/release/app-release.apk" "$OUT/SeaDogs.apk"
echo "APK prêt : $OUT/SeaDogs.apk"
