#!/usr/bin/env bash
# Build the signed Vela Android APK (arm64) on this Mac.
#
# Prerequisites (installed once, see vela-dev skill "Android 目标"):
#   - JDK 17 via Homebrew (keg-only, located through JAVA_HOME)
#   - Android command-line SDK at /opt/homebrew/share/android-commandlinetools
#   - Flutter SDK at $FLUTTER_SDK (defaults to ~/code/flutter-sdk/flutter,
#     a durable location — the scratch dir is pruned after 24h idle)
#   - desktop/android/key.properties pointing at the release keystore
#
# Output: desktop/build/app/outputs/flutter-apk/app-release.apk
#         (copied to bin/Vela-<version>-android-arm64.apk)
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
cd "$SCRIPT_DIR/.."   # desktop/

export JAVA_HOME="${JAVA_HOME:-/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home}"
FLUTTER_SDK="${FLUTTER_SDK:-$HOME/code/flutter-sdk/flutter}"
export PATH="$FLUTTER_SDK/bin:$JAVA_HOME/bin:$PATH"
export ANDROID_HOME="${ANDROID_HOME:-/opt/homebrew/share/android-commandlinetools}"
export ANDROID_SDK_ROOT="$ANDROID_HOME"
export FLUTTER_STORAGE_BASE_URL="${FLUTTER_STORAGE_BASE_URL:-https://storage.flutter-io.cn}"
# PUB_HOSTED_URL stays on pub.dev: a mirror here rewrites pubspec.lock.

# Release certificate this build must be signed with. Installed devices only
# accept an in-app update from the same key, so a different keystore here means
# those devices can never update again — fail loudly instead of shipping it.
EXPECTED_SIGNER_SHA256="8a199a34d369692d59e017f15165affeb983fa783b1f2fa175f398a86dc8a364"

[ -x "$FLUTTER_SDK/bin/flutter" ] || { echo "flutter SDK not found at $FLUTTER_SDK" >&2; exit 1; }
[ -f android/key.properties ] || { echo "android/key.properties missing — release signing would fail" >&2; exit 1; }

# Newest installed build-tools; apksigner lives there.
APKSIGNER="$(ls -d "$ANDROID_HOME"/build-tools/*/apksigner 2>/dev/null | sort -V | tail -1)"
[ -x "$APKSIGNER" ] || { echo "apksigner not found under $ANDROID_HOME/build-tools/*" >&2; exit 1; }

flutter build apk --release --target-platform android-arm64 -t lib/main_android.dart

APK=build/app/outputs/flutter-apk/app-release.apk
[ -f "$APK" ] || { echo "APK not produced" >&2; exit 1; }

CERTS="$("$APKSIGNER" verify --print-certs "$APK")"
echo "$CERTS" | grep -E '^Signer #1 certificate (DN|SHA-256)'
ACTUAL="$(echo "$CERTS" | sed -n 's/^Signer #1 certificate SHA-256 digest: //p')"
if [ "$ACTUAL" != "$EXPECTED_SIGNER_SHA256" ]; then
  echo "signer mismatch: got $ACTUAL, expected $EXPECTED_SIGNER_SHA256" >&2
  exit 1
fi

VERSION="$(grep -E '^version:' pubspec.yaml | awk '{print $2}' | cut -d+ -f1)"
BIN_DIR="$SCRIPT_DIR/../../bin"
OUT="$BIN_DIR/Vela-$VERSION-android-arm64.apk"
mkdir -p "$BIN_DIR"
cp "$APK" "$OUT"
shasum -a 256 "$OUT"
echo "OK $OUT"
