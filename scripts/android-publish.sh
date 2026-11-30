#!/bin/zsh
# Publish an Android build to downloads.deemwar.com so phones update themselves (no adb).
# Usage: sec run CLOUDFLARE_ALLPURPOSE_TOKEN,CLOUDFLARE_ACCOUNT_ID -- scripts/android-publish.sh <version>   e.g. 2026.11.29.1210-wa2
# (the version as in the dist/android file names; NOTES="..." sets what the Updates screen shows as new).
# It uploads the engine .so and the APK, backs up update.json, then sets its android-arm64-engine entry (engine
# updates without reinstalling) and its android-app entry (the Updates screen offers "Download new app" when
# the APK's versionCode is newer than the installed one). The android-app entry is replaced only when the app
# itself changed since the published APK (the android/ tree, or the llama-server/wacli helpers inside it); an
# engine-only release keeps the old entry, so phones are not offered a new APK. FORCE_APK=1 always replaces it.
set -eu
cd "${0:A:h}/.."
V=$1; SO=dist/android/libownshop-$V.so; APK=dist/android/ownshop-$V.apk
CODEF=dist/android/ownshop-$V.code
[ -f $SO ] && [ -f $APK ] && [ -f $CODEF ] || { echo "missing $SO, $APK or $CODEF (scripts/android-build.sh)"; exit 1; }
SEMVER=${V/-/+}
KID=$(curl -s -H "Authorization: Bearer $CLOUDFLARE_ALLPURPOSE_TOKEN" https://api.cloudflare.com/client/v4/user/tokens/verify | python3 -I -c 'import json,sys;print(json.load(sys.stdin)["result"]["id"])')
SEC=$(printf %s "$CLOUDFLARE_ALLPURPOSE_TOKEN" | shasum -a 256 | cut -d' ' -f1)
export RCLONE_CONFIG_R2_TYPE=s3 RCLONE_CONFIG_R2_PROVIDER=Cloudflare RCLONE_CONFIG_R2_ACCESS_KEY_ID=$KID RCLONE_CONFIG_R2_SECRET_ACCESS_KEY=$SEC
export RCLONE_CONFIG_R2_ENDPOINT=https://$CLOUDFLARE_ACCOUNT_ID.r2.cloudflarestorage.com RCLONE_CONFIG_R2_NO_CHECK_BUCKET=true
B=r2:deemwar-downloads/ownshopai
rclone copyto $SO $B/android/libownshop-$V.so
T=$(mktemp -d)
curl -fsS https://downloads.deemwar.com/ownshopai/update.json -o $T/old.json
rclone copyto $T/old.json $B/previous/update-$(date +%Y%m%d%H%M%S).json
APKNEW=1
same() { [ "$(unzip -p "$OLDF" $1 | shasum -a 256)" = "$(unzip -p $APK $1 | shasum -a 256)" ] }
OLDV=$(python3 -I -c 'import json,sys;print(json.load(open(sys.argv[1]))["files"].get("android-app",{}).get("version",""))' $T/old.json)
OLDC=${OLDV##*+}; OLDF=dist/android/ownshop-${OLDV/+/-}.apk
if [ "${FORCE_APK:-0}" != 1 ] && [ -n "$OLDV" ] && git cat-file -e "$OLDC^{commit}" 2>/dev/null && [ -f "$OLDF" ] &&
   git diff --quiet "$OLDC" -- android scripts/android-build.sh &&
   same lib/arm64-v8a/libllama-server.so &&
   same lib/arm64-v8a/libwacli.so; then
  APKNEW=0; echo "app unchanged since $OLDV: engine only (FORCE_APK=1 to ship the APK anyway)"
fi
if [ $APKNEW = 1 ]; then rclone copyto $APK $B/android/ownshop-$V.apk; rclone copyto $APK $B/android/ownshop.apk; fi
python3 -I - $T/old.json $T/new.json $V $SEMVER $(shasum -a 256 $SO | cut -d' ' -f1) $(shasum -a 256 $APK | cut -d' ' -f1) $(cat $CODEF) "${NOTES:-}" $APKNEW <<'PY'
import json,sys
o,n,v,sv,sha,asha,code,notes,apknew=sys.argv[1:]
m=json.load(open(o))
base="https://downloads.deemwar.com/ownshopai/android/"
m["files"]["android-arm64-engine"]={"url":f"{base}libownshop-{v}.so","sha256":sha,"version":sv,"notes":notes}
if apknew=="1": m["files"]["android-app"]={"url":f"{base}ownshop-{v}.apk","sha256":asha,"version":sv,"code":int(code),"notes":notes}
json.dump(m,open(n,"w"))
PY
rclone copyto $T/new.json $B/update.json
echo "published $SEMVER (apk: $APKNEW)"
