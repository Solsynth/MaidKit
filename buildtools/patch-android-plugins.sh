#!/usr/bin/env bash
# Patches Flutter plugin Gradle scripts in the pub cache so Android builds work
# on Gradle 9 / AGP 9 with compileSdk 37.
#
# 1. CargoKit (bundled with super_native_extensions 0.9.1 and
#    irondash_engine_context 0.5.5):
#    - Calls Project.exec, removed in Gradle 9. Replace it with the injected
#      ExecOperations service.
#    - Parses android.compileSdkVersion with substring(8). AGP 9 reports API
#      37 as "android-37.0" (API 37 introduced minor SDK levels), so
#      substring(8) yields "37.0" and `as int` throws NumberFormatException:
#      For input string: "37.0". Extract the leading integer instead.
# 2. flutter_inappwebview_android 1.1.3 (pulled via solar_network_foundation):
#    - Calls getDefaultProguardFile('proguard-android.txt'), rejected by AGP 9
#      because it includes -dontoptimize. Use proguard-android-optimize.txt.
#
# Remove each patch once its package ships the fix upstream.
# Idempotent: safe to run on every `flutter pub get` / build.
set -euo pipefail

PUB_CACHE="${PUB_CACHE:-$HOME/.pub-cache}"
HOSTED_DIR="$PUB_CACHE/hosted/pub.dev"

if [ ! -d "$HOSTED_DIR" ]; then
  echo "Pub cache not found at $HOSTED_DIR" >&2
  exit 1
fi

python3 - "$HOSTED_DIR" <<'PY'
import glob
import os
import sys

hosted_dir = sys.argv[1]
patterns = [
    os.path.join(hosted_dir, "irondash_engine_context-*", "cargokit", "gradle", "plugin.gradle"),
    os.path.join(hosted_dir, "super_native_extensions-*", "cargokit", "gradle", "plugin.gradle"),
]

files = sorted({path for pattern in patterns for path in glob.glob(pattern)})
if not files:
    sys.exit("Could not find any cargokit Gradle plugins to patch.")

for path in files:
    with open(path, "r", encoding="utf-8") as f:
        original = f.read()
    content = original

    # 1. Project.exec -> injected ExecOperations.
    if "project.exec {" in content:
        content = content.replace("project.exec {", "execOperations.exec {")
        if "import org.gradle.process.ExecOperations" not in content:
            content = content.replace(
                "import org.apache.tools.ant.taskdefs.condition.Os\n",
                "import org.apache.tools.ant.taskdefs.condition.Os\n"
                "import org.gradle.process.ExecOperations\n"
                "import javax.inject.Inject\n",
                1,
            )
        if "abstract ExecOperations getExecOperations()" not in content:
            content = content.replace(
                "abstract class CargoKitBuildTask extends DefaultTask {\n",
                "abstract class CargoKitBuildTask extends DefaultTask {\n\n"
                "    @Inject\n"
                "    abstract ExecOperations getExecOperations()\n",
                1,
            )

    # 2. compileSdkVersion.substring(8) -> leading integer.
    old_sdk = "compileSdkVersion = plugin.project.android.compileSdkVersion.substring(8) as int"
    new_sdk = "compileSdkVersion = (plugin.project.android.compileSdkVersion =~ /[0-9]+/)[0] as int"
    if old_sdk in content:
        content = content.replace(old_sdk, new_sdk)

    if content == original:
        print(f"OK (already patched or fixed upstream): {path}")
    else:
        with open(path, "w", encoding="utf-8") as f:
            f.write(content)
        print(f"Patched: {path}")

# AGP 9 rejects proguard-android.txt because it includes -dontoptimize.
proguard_files = sorted(
    set(
        glob.glob(os.path.join(hosted_dir, "*", "android", "build.gradle"))
        + glob.glob(os.path.join(hosted_dir, "*", "android", "build.gradle.kts"))
    )
)
proguard_patched = 0
for path in proguard_files:
    with open(path, "r", encoding="utf-8") as f:
        original = f.read()
    if "proguard-android.txt" not in original:
        continue
    content = original.replace("proguard-android.txt", "proguard-android-optimize.txt")
    with open(path, "w", encoding="utf-8") as f:
        f.write(content)
    proguard_patched += 1
    print(f"Patched ProGuard default: {path}")

if proguard_patched == 0:
    print("OK (no proguard-android.txt references found).")
PY
