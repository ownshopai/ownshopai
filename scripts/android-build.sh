#!/bin/sh
# Build OwnShop AI for Android (arm64): the engine libownshop.so (this repo, -buildmode=c-shared, NDK clang),
# the two helpers as lib*.so (static linux-arm64 llama-server and wacli from scripts/linux-arm64.sh, which
# run on Android as they are), then the APK (android/, Gradle). Makes:
#   dist/android/libownshop-<version>.so    the engine alone (what an update downloads; "+" in the version is "-" here)
#   dist/android/ownshop-<version>.apk      the app
# Needs: go, the Android NDK (ANDROID_NDK_HOME or the SDK's ndk/), JDK 17 or 21, bundled/linux-arm64/ (task linux-arm64).
set -eu
ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"
VERSION=${VERSION:-$(date -u +%Y.%m.%d.%H%M)+$(git rev-parse --short HEAD 2>/dev/null || echo nogit)}
SDK=${ANDROID_HOME:-${ANDROID_SDK_ROOT:-/opt/homebrew/share/android-commandlinetools}}
NDK=${ANDROID_NDK_HOME:-$(ls -d "$SDK"/ndk/* | sort | tail -1)}
CC=$(ls -d "$NDK"/toolchains/llvm/prebuilt/*/bin/aarch64-linux-android29-clang | head -1)
HELPERS=${HELPERS:-$ROOT/bundled/linux-arm64}
FILEV=$(printf %s "$VERSION" | tr '+' '-') # file names without "+" (URLs)
# the APK's versionCode: minutes since 2026-01-01 UTC, so every build is newer than the last (the Updates screen compares it)
CODE=${APP_CODE:-$(( ($(date -u +%s) - 1767225600) / 60 ))}
OUT=$ROOT/dist/android
JNI=$ROOT/android/app/src/main/jniLibs/arm64-v8a
mkdir -p "$OUT" "$JNI"

# whisper.cpp and libopus for voice notes (build tag "voice"), static, with the NDK; cached in third_party/android
TP=$ROOT/third_party; TA=$TP/android
test -d "$TP/whisper.cpp" || git clone -q --depth 1 --branch "${WHISPER_VERSION:-v1.9.0}" https://github.com/ggml-org/whisper.cpp "$TP/whisper.cpp"
test -d "$TP/opus" || git clone -q --depth 1 --branch v1.5.2 https://github.com/xiph/opus "$TP/opus"
ndk() { src=$1 build=$2; shift 2
  test -f "$build/.done" && return
  cmake -S "$src" -B "$build" -G "Unix Makefiles" -DCMAKE_TOOLCHAIN_FILE="$NDK/build/cmake/android.toolchain.cmake" \
    -DANDROID_ABI=arm64-v8a -DANDROID_PLATFORM=android-29 -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF \
    -DGGML_NATIVE=OFF -DGGML_OPENMP=OFF -DCMAKE_POSITION_INDEPENDENT_CODE=ON \
    "-DCMAKE_C_FLAGS=-mcpu=cortex-a55" "-DCMAKE_CXX_FLAGS=-mcpu=cortex-a55" "$@" >/dev/null
  cmake --build "$build" -j 8 >/dev/null && touch "$build/.done"
}
ndk "$TP/whisper.cpp" "$TA/whisper" -DWHISPER_BUILD_TESTS=OFF -DWHISPER_BUILD_EXAMPLES=OFF
ndk "$TP/opus" "$TA/opus" -DOPUS_BUILD_TESTING=OFF -DOPUS_BUILD_PROGRAMS=OFF

echo "engine $VERSION"
CGO_ENABLED=1 GOOS=android GOARCH=arm64 CC="$CC" go build -buildmode=c-shared -tags voice -trimpath \
  -ldflags "-s -w -X main.version=$VERSION" -o "$OUT/libownshop-$FILEV.so" .
rm -f "$OUT/libownshop-$FILEV.h"
cp "$OUT/libownshop-$FILEV.so" "$JNI/libownshop.so"
test -f "$HELPERS/llama-server" -a -f "$HELPERS/wacli" || { echo "helpers missing in $HELPERS (task linux-arm64)"; exit 1; }
cp "$HELPERS/llama-server" "$JNI/libllama-server.so"
cp "$HELPERS/wacli" "$JNI/libwacli.so"

echo "apk"
if [ -z "${JAVA_HOME:-}" ]; then
  for j in /opt/homebrew/opt/openjdk@21 /opt/homebrew/opt/openjdk@17; do test -d "$j" && JAVA_HOME=$j/libexec/openjdk.jdk/Contents/Home && break; done
  export JAVA_HOME
fi
echo "sdk.dir=$SDK" > android/local.properties
(cd android && ./gradlew -q ${GRADLE_TASK:-assembleDebug} -PengineVersion="$VERSION" -PappCode="$CODE")
APK=$(ls -t android/app/build/outputs/apk/*/*.apk | head -1)
cp "$APK" "$OUT/ownshop-$FILEV.apk"
echo "$CODE" > "$OUT/ownshop-$FILEV.code"
ls -l "$OUT/ownshop-$FILEV.apk" "$OUT/libownshop-$FILEV.so"
