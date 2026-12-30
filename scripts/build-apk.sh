#!/usr/bin/env bash
set -euo pipefail

# Reproducible CLI build script for Garland release APK (no Gradle/AndroidX bloat).
# Builds native Go core (libgarland.so), packages offline UI assets, compiles Java
# against android.jar API 35, dexes with d8, aligns (16 KB), signs (v2/v3) and verifies.
#
# Signing credentials (fail-closed — no silent random key generation):
#   Option A (PK8 + PEM): SIGNING_KEY_PK8=/path/to/key.pk8 SIGNING_CERT_PEM=/path/to/cert.pem
#   Option B (Keystore):  KEYSTORE_PATH=/path/to/release.keystore KEY_ALIAS=... KEY_PASS=...
#   Debug override only:  ALLOW_EPHEMERAL_DEBUG_KEY=1 (generates a one-time throwaway key)
#   Optional cert check:  EXPECTED_CERT_SHA256=<64-hex SHA-256 of signer certificate>

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SDK_ROOT="${ANDROID_SDK_ROOT:-/tmp/android-sdk}"
JAVA_HOME="${JAVA_HOME:-$SDK_ROOT/jdk}"
BUILD_TOOLS="${ANDROID_BUILD_TOOLS:-$SDK_ROOT/build-tools/35.0.0}"
PLATFORM_JAR="${ANDROID_PLATFORM_JAR:-$SDK_ROOT/platforms/android-35/android.jar}"
NDK_DIR="${ANDROID_NDK_HOME:-$(ls -d "$SDK_ROOT"/ndk/* 2>/dev/null | sort -V | tail -n 1 || true)}"
ANDROID_ABI="${ANDROID_ABI:-arm64-v8a}"
OUT_APK="${OUT_APK:-/tmp/garland-release.apk}"

SIGNING_KEY_PK8="${SIGNING_KEY_PK8:-}"
SIGNING_CERT_PEM="${SIGNING_CERT_PEM:-}"
KEYSTORE_PATH="${KEYSTORE_PATH:-}"
KEY_ALIAS="${KEY_ALIAS:-garland}"
KEY_PASS="${KEY_PASS:-}"
ALLOW_EPHEMERAL_DEBUG_KEY="${ALLOW_EPHEMERAL_DEBUG_KEY:-0}"
EXPECTED_CERT_SHA256="${EXPECTED_CERT_SHA256:-}"

# Validate signing material up front before running a build.
SIGN_MODE=""
if [[ -n "$SIGNING_KEY_PK8" || -n "$SIGNING_CERT_PEM" ]]; then
  if [[ -z "$SIGNING_KEY_PK8" || -z "$SIGNING_CERT_PEM" ]]; then
    echo "ERROR: both SIGNING_KEY_PK8 and SIGNING_CERT_PEM must be set together." >&2
    exit 1
  fi
  if [[ ! -f "$SIGNING_KEY_PK8" || ! -r "$SIGNING_KEY_PK8" ]]; then
    echo "ERROR: SIGNING_KEY_PK8 file not found or unreadable: $SIGNING_KEY_PK8" >&2
    exit 1
  fi
  if [[ ! -f "$SIGNING_CERT_PEM" || ! -r "$SIGNING_CERT_PEM" ]]; then
    echo "ERROR: SIGNING_CERT_PEM file not found or unreadable: $SIGNING_CERT_PEM" >&2
    exit 1
  fi
  SIGN_MODE="pk8"
elif [[ -n "$KEYSTORE_PATH" ]]; then
  if [[ ! -f "$KEYSTORE_PATH" || ! -r "$KEYSTORE_PATH" ]]; then
    echo "ERROR: KEYSTORE_PATH file not found or unreadable: $KEYSTORE_PATH" >&2
    exit 1
  fi
  if [[ -z "$KEY_PASS" ]]; then
    echo "ERROR: KEY_PASS must be set when signing with KEYSTORE_PATH." >&2
    exit 1
  fi
  SIGN_MODE="keystore"
elif [[ "$ALLOW_EPHEMERAL_DEBUG_KEY" == "1" ]]; then
  SIGN_MODE="ephemeral"
else
  cat >&2 <<'EOF'
ERROR: APK signing credentials are required (refusing to generate a random ephemeral key).
Provide one of:
  1) SIGNING_KEY_PK8=/path/to/key.pk8 and SIGNING_CERT_PEM=/path/to/cert.pem
  2) KEYSTORE_PATH=/path/to/release.keystore with KEY_ALIAS and KEY_PASS
  3) ALLOW_EPHEMERAL_DEBUG_KEY=1 (explicitly opt into a one-time throwaway debug key)
EOF
  exit 1
fi

export JAVA_HOME
export PATH="$JAVA_HOME/bin:$BUILD_TOOLS:$PATH"

for req in "$PLATFORM_JAR" "$BUILD_TOOLS/aapt2" "$BUILD_TOOLS/d8" "$BUILD_TOOLS/zipalign" "$BUILD_TOOLS/apksigner" "$NDK_DIR"; do
  if [[ -z "$req" || ! -e "$req" ]]; then
    echo "ERROR: required Android toolchain path missing: $req" >&2
    exit 1
  fi
done

case "$ANDROID_ABI" in
  arm64-v8a)
    GO_ARCH="arm64"
    NDK_TRIPLE="aarch64-linux-android26-clang"
    ;;
  armeabi-v7a)
    GO_ARCH="arm"
    NDK_TRIPLE="armv7a-linux-androideabi26-clang"
    ;;
  x86_64)
    GO_ARCH="amd64"
    NDK_TRIPLE="x86_64-linux-android26-clang"
    ;;
  *)
    echo "ERROR: unsupported ANDROID_ABI=$ANDROID_ABI" >&2
    exit 1
    ;;
esac

NDK_CC="$NDK_DIR/toolchains/llvm/prebuilt/linux-x86_64/bin/$NDK_TRIPLE"
if [[ ! -x "$NDK_CC" ]]; then
  echo "ERROR: NDK compiler not found: $NDK_CC" >&2
  exit 1
fi

WORK_DIR="$(mktemp -d /tmp/garland-apk-build.XXXXXX)"
trap 'rm -rf "$WORK_DIR"' EXIT

echo "==> [1/6] Building native Go JNI library ($ANDROID_ABI)..."
mkdir -p "$WORK_DIR/lib/$ANDROID_ABI"
(
  cd "$ROOT_DIR"
  GOOS=android GOARCH="$GO_ARCH" CGO_ENABLED=1 CC="$NDK_CC" \
    CGO_LDFLAGS="-Wl,-z,max-page-size=16384" \
    go build -buildmode=c-shared -trimpath -ldflags="-s -w" \
    -o "$WORK_DIR/lib/$ANDROID_ABI/libgarland.so" ./cmd/garlandjni
)
rm -f "$WORK_DIR/lib/$ANDROID_ABI/libgarland.h"

echo "==> [2/6] Staging offline UI assets & compiling Android resources..."
mkdir -p "$WORK_DIR/assets/ui" "$WORK_DIR/res_compiled" "$WORK_DIR/gen" "$WORK_DIR/classes" "$WORK_DIR/dex"
cp -R "$ROOT_DIR/ui/." "$WORK_DIR/assets/ui/"

aapt2 compile --dir "$ROOT_DIR/android/res" -o "$WORK_DIR/res_compiled/res.zip"
aapt2 link \
  -I "$PLATFORM_JAR" \
  --manifest "$ROOT_DIR/android/AndroidManifest.xml" \
  -A "$WORK_DIR/assets" \
  --java "$WORK_DIR/gen" \
  --min-sdk-version 26 \
  --target-sdk-version 35 \
  --version-code 2 \
  --version-name "1.1.0" \
  -o "$WORK_DIR/unsigned.apk" \
  "$WORK_DIR/res_compiled/res.zip"

echo "==> [3/6] Compiling Java sources & dexing..."
mapfile -t JAVA_FILES < <(find "$ROOT_DIR/android/java" "$WORK_DIR/gen" -name '*.java' | sort)
javac --release 11 -encoding UTF-8 -classpath "$PLATFORM_JAR" -d "$WORK_DIR/classes" "${JAVA_FILES[@]}"

mapfile -t CLASS_FILES < <(find "$WORK_DIR/classes" -name '*.class' | sort)
"$BUILD_TOOLS/d8" --release --min-api 26 --lib "$PLATFORM_JAR" --output "$WORK_DIR/dex" "${CLASS_FILES[@]}"

echo "==> [4/6] Packing classes.dex and lib/$ANDROID_ABI/libgarland.so into APK..."
python3 - "$WORK_DIR/unsigned.apk" "$WORK_DIR/dex/classes.dex" "$WORK_DIR/lib/$ANDROID_ABI/libgarland.so" "lib/$ANDROID_ABI/libgarland.so" <<'PY'
import sys, zipfile
apk_path, dex_path, so_path, so_arc = sys.argv[1:5]
with zipfile.ZipFile(apk_path, "a") as zf:
    zf.write(dex_path, "classes.dex", compress_type=zipfile.ZIP_DEFLATED)
    zf.write(so_path, so_arc, compress_type=zipfile.ZIP_STORED)
PY

echo "==> [5/6] Aligning APK (16 KB native lib page alignment)..."
"$BUILD_TOOLS/zipalign" -f -P 16 4 "$WORK_DIR/unsigned.apk" "$WORK_DIR/aligned.apk"

echo "==> [6/6] Signing & verifying release APK (v2/v3, mode=$SIGN_MODE)..."
mkdir -p "$(dirname "$OUT_APK")"

if [[ "$SIGN_MODE" == "pk8" ]]; then
  "$BUILD_TOOLS/apksigner" sign \
    --key "$SIGNING_KEY_PK8" \
    --cert "$SIGNING_CERT_PEM" \
    --v1-signing-enabled true \
    --v2-signing-enabled true \
    --v3-signing-enabled true \
    --out "$OUT_APK" \
    "$WORK_DIR/aligned.apk"
elif [[ "$SIGN_MODE" == "keystore" ]]; then
  "$BUILD_TOOLS/apksigner" sign \
    --ks "$KEYSTORE_PATH" \
    --ks-key-alias "$KEY_ALIAS" \
    --ks-pass "pass:$KEY_PASS" \
    --key-pass "pass:$KEY_PASS" \
    --v1-signing-enabled true \
    --v2-signing-enabled true \
    --v3-signing-enabled true \
    --out "$OUT_APK" \
    "$WORK_DIR/aligned.apk"
else
  echo "WARNING: ALLOW_EPHEMERAL_DEBUG_KEY=1 — generating one-time debug key (cannot upgrade over other builds)." >&2
  EPHEMERAL_KS="$WORK_DIR/ephemeral-debug.keystore"
  EPHEMERAL_PASS="ephemeral-debug-pass"
  keytool -genkeypair -v \
    -keystore "$EPHEMERAL_KS" \
    -alias "debug" \
    -keyalg RSA -keysize 2048 -validity 30 \
    -storepass "$EPHEMERAL_PASS" -keypass "$EPHEMERAL_PASS" \
    -dname "CN=Garland Debug, OU=Debug, O=Garland, L=Local, S=Local, C=US" >/dev/null 2>&1
  "$BUILD_TOOLS/apksigner" sign \
    --ks "$EPHEMERAL_KS" \
    --ks-key-alias "debug" \
    --ks-pass "pass:$EPHEMERAL_PASS" \
    --key-pass "pass:$EPHEMERAL_PASS" \
    --v1-signing-enabled true \
    --v2-signing-enabled true \
    --v3-signing-enabled true \
    --out "$OUT_APK" \
    "$WORK_DIR/aligned.apk"
fi

"$BUILD_TOOLS/zipalign" -c -P 16 4 "$OUT_APK"
VERIFY_OUT="$("$BUILD_TOOLS/apksigner" verify --verbose --print-certs "$OUT_APK")"
printf '%s\n' "$VERIFY_OUT"

if [[ -n "$EXPECTED_CERT_SHA256" ]]; then
  NORM_EXPECTED="$(printf '%s' "$EXPECTED_CERT_SHA256" | tr '[:upper:]' '[:lower:]' | tr -d ':[:space:]')"
  ACTUAL_SHA256="$(printf '%s\n' "$VERIFY_OUT" | sed -n 's/^Signer #1 certificate SHA-256 digest:[[:space:]]*//p' | head -n 1 | tr '[:upper:]' '[:lower:]' | tr -d ':[:space:]')"
  if [[ -z "$ACTUAL_SHA256" || "$ACTUAL_SHA256" != "$NORM_EXPECTED" ]]; then
    echo "ERROR: APK certificate SHA-256 mismatch: expected=$NORM_EXPECTED actual=${ACTUAL_SHA256:-<missing>}" >&2
    exit 1
  fi
  echo "Certificate SHA-256 verified: $ACTUAL_SHA256"
fi

"$BUILD_TOOLS/aapt2" dump badging "$OUT_APK" | head -n 25
ls -lh "$OUT_APK"
