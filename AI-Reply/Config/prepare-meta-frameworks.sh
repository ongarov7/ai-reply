#!/bin/sh
set -eu

[ "$PLATFORM_NAME" = iphoneos ] || exit 0

# Meta SDK 19.0.1 includes an arm64e slice that can prevent FairPlay
# from loading the framework after App Store updates on iOS 17 and 18.
# https://github.com/meta/facebook-ios-sdk/issues/3997
thin_binary=$(mktemp "${DERIVED_FILE_DIR}/meta-arm64.XXXXXX")
trap 'rm -f "$thin_binary"' EXIT

for framework_name in FBAEMKit FBSDKCoreKit FBSDKCoreKit_Basics; do
    framework="$TARGET_BUILD_DIR/$FRAMEWORKS_FOLDER_PATH/$framework_name.framework"
    binary="$framework/$framework_name"
    if [ ! -f "$binary" ]; then
        echo "error: Missing Meta SDK framework $framework_name"
        exit 1
    fi
    if xcrun lipo "$binary" -verify_arch arm64e; then
        xcrun lipo "$binary" -remove arm64e -output "$thin_binary"
        cat "$thin_binary" > "$binary"
        if [ -n "${EXPANDED_CODE_SIGN_IDENTITY:-}" ]; then
            /usr/bin/codesign --force --sign "$EXPANDED_CODE_SIGN_IDENTITY" --timestamp=none "$framework"
        fi
    fi
done
