#!/usr/bin/env bash
# Patches cargokit's Gradle plugin in the pub cache so Android builds work on
# Gradle 9 / AGP 9 with compileSdk 37.
#
# super_native_extensions 0.9.1 and irondash_engine_context 0.5.5 bundle
# cargokit's plugin.gradle, which has two incompatibilities:
#
# 1. It calls Project.exec, removed in Gradle 9. Replace it with the injected
#    ExecOperations service.
# 2. It parses android.compileSdkVersion with substring(8). AGP 9 reports API
#    37 as "android-37.0" (API 37 introduced minor SDK levels), so substring(8)
#    yields "37.0" and `as int` throws NumberFormatException: For input string:
#    "37.0". Extract the leading integer instead.
#
# Remove this script once super_native_extensions ships a cargokit with both
# fixes (0.10+ moves to native assets and drops cargokit).
#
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
PY
