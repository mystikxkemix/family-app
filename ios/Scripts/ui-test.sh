#!/usr/bin/env bash
# Runs the UI tests in the simulator against a throwaway API and MongoDB.
#
# 1. Starts MongoDB, a fake Jellyfin (and weather service) and the API (built from ../api) in Docker,
#    on a private network.
# 2. Gives the API a throwaway admin account (ADMIN_USERNAME / ADMIN_PASSWORD).
# 3. Writes build/ui-test/settings.json (server address + admin account), read
#    by the tests.
# 4. Runs the tests, then removes the containers.
#
# Usage: Scripts/ui-test.sh ["iPhone 17"]   (device type, optional)
#        Scripts/ui-test.sh "iPad Air 11-inch (M3)"
#        Scripts/ui-test.sh "iPhone 17" -only-testing:FamilyAppUITests/FamilyAppUITests/testWeeklyChore
# What follows the device type goes to xcodebuild.
# The tests run on their own simulator per device type, "FamilyApp UI Tests -
# <device type>", created once: other simulators are never touched. Run one
# device type at a time (the test API uses fixed container names and port).
# Screenshots end up in build/ui-test/screenshots/<device type>.
set -euo pipefail

cd "$(dirname "$0")/.."
device_type="${1:-iPhone 17}"
simulator_name="FamilyApp UI Tests - ${device_type}"
# Folder-safe name of the device type, for the screenshots.
device_slug=$(printf '%s' "$device_type" | tr -c 'A-Za-z0-9' '-')
port=8188
prefix=family-uitest
work=build/ui-test

watcher=""
cleanup() {
  if [ -n "$watcher" ]; then kill "$watcher" 2>/dev/null || true; fi
  docker rm -f "${prefix}-api" "${prefix}-mongo" "${prefix}-jellyfin" >/dev/null 2>&1 || true
  docker network rm "${prefix}" >/dev/null 2>&1 || true
}
trap cleanup EXIT
cleanup

echo "Starting MongoDB, a fake Jellyfin and the API..."
mkdir -p "$work"
docker network create "${prefix}" >/dev/null
docker run -d --name "${prefix}-mongo" --network "${prefix}" mongo:8 >/dev/null
# A fake Jellyfin (nginx with fixed answers), see Scripts/fake-jellyfin.conf.
# It also answers as Open-Meteo, with the files of Scripts/fake-weather.py.
python3 -I Scripts/fake-weather.py "${work}/weather"
docker run -d --name "${prefix}-jellyfin" --network "${prefix}" \
  -v "$(pwd)/Scripts/fake-jellyfin.conf:/etc/nginx/conf.d/default.conf:ro" \
  -v "$(pwd)/${work}/weather:/weather:ro" nginx:1.27-alpine >/dev/null
until docker exec "${prefix}-mongo" mongosh --quiet --eval 'db.runCommand({ ping: 1 }).ok' >/dev/null 2>&1; do sleep 1; done
docker build -q -t family-api:uitest ../api >/dev/null
admin_password="uitest-$(openssl rand -hex 6)"
# The API settings file: Jellyfin, Radarr and Sonarr (all faked by the same container).
cat > "${work}/api-settings.json" <<JSON
{ "jellyfin": { "url": "http://${prefix}-jellyfin:8096", "apiKey": "uitest-key" },
  "radarr": { "url": "http://${prefix}-jellyfin:8096", "apiKey": "uitest-key" },
  "sonarr": { "url": "http://${prefix}-jellyfin:8096/sonarr", "apiKey": "uitest-key" } }
JSON
chmod 644 "${work}/api-settings.json"
docker run -d --name "${prefix}-api" --network "${prefix}" -p "${port}:8080" \
  -v "$(pwd)/${work}/api-settings.json:/data/settings.json:ro" \
  -e "GEOCODER_URL=off" \
  -e "WEATHER_URL=http://${prefix}-jellyfin:8096" \
  -e "WEATHER_ARCHIVE_URL=http://${prefix}-jellyfin:8096" \
  -e "MONGODB_URI=mongodb://${prefix}-mongo:27017" \
  -e "ADMIN_USERNAME=admin" -e "ADMIN_PASSWORD=${admin_password}" family-api:uitest >/dev/null
for _ in $(seq 1 30); do
  curl -fs "http://localhost:${port}/healthz" >/dev/null && break
  sleep 1
done
curl -fs "http://localhost:${port}/healthz" >/dev/null || { echo "The API did not start"; docker logs "${prefix}-api"; exit 1; }

screenshots="${work}/screenshots/${device_slug}"
rm -rf "$screenshots" "${work}/result.xcresult"
mkdir -p "$screenshots"
cat > "${work}/settings.json" <<JSON
{
  "serverURL": "http://localhost:${port}",
  "adminUsername": "admin",
  "adminPassword": "${admin_password}",
  "screenshotsDir": "$(pwd)/${screenshots}"
}
JSON

# The offline test cannot reach Docker itself: it drops a file "api-stop" or
# "api-start" here and waits for "<name>-done".
rm -f "${work}"/api-stop "${work}"/api-start "${work}"/api-*-done
(
  while true; do
    if [ -f "${work}/api-stop" ]; then
      rm "${work}/api-stop"
      docker stop "${prefix}-api" >/dev/null
      touch "${work}/api-stop-done"
    fi
    if [ -f "${work}/api-start" ]; then
      rm "${work}/api-start"
      docker start "${prefix}-api" >/dev/null
      for _ in $(seq 1 30); do
        curl -fs "http://localhost:${port}/healthz" >/dev/null && break
        sleep 1
      done
      touch "${work}/api-start-done"
    fi
    sleep 0.5
  done
) &
watcher=$!

# Find or create the dedicated simulator.
simulator=$(xcrun simctl list devices available -j | python3 -c '
import json, sys
name = sys.argv[1]
for devices in json.load(sys.stdin)["devices"].values():
    for device in devices:
        if device["name"] == name:
            print(device["udid"]); sys.exit()
' "$simulator_name")
if [ -z "$simulator" ]; then
  simulator=$(xcrun simctl create "$simulator_name" "$device_type")
fi

xcodegen generate --quiet
echo "Running the UI tests on ${simulator_name} (${simulator})..."
xcodebuild test \
  -project FamilyApp.xcodeproj -scheme FamilyApp \
  -destination "id=${simulator}" \
  -derivedDataPath "${work}/derived" \
  -resultBundlePath "${work}/result.xcresult" \
  -test-timeouts-enabled YES -default-test-execution-time-allowance 900 \
  -quiet "${@:2}"
echo "UI tests passed. Screenshots: $(pwd)/${screenshots}"
