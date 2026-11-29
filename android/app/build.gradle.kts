// OwnShop AI for Android: a thin shell around the Go engine (libownshop.so, built from the repo root by
// scripts/android-build.sh). The shell rarely changes; the engine (and the owner pages it serves) is
// updated without reinstalling. No AndroidX or other libraries: only the Android framework.
plugins {
    id("com.android.application")
}

android {
    namespace = "com.deemwar.ownshop"
    compileSdk = 35

    defaultConfig {
        applicationId = "com.deemwar.ownshop"
        minSdk = 29
        targetSdk = 35
        versionCode = ((project.findProperty("appCode") as String?) ?: "1").toInt()
        versionName = (project.findProperty("engineVersion") as String?) ?: "dev"
        ndk { abiFilters += "arm64-v8a" }
        // the engine version inside this APK (scripts/android-build.sh passes it)
        buildConfigField("String", "ENGINE_VERSION", "\"" + ((project.findProperty("engineVersion") as String?) ?: "dev") + "\"")
    }

    buildFeatures { buildConfig = true }

    // llama-server and wacli are executables shipped as lib*.so: they must be unpacked on install so
    // they can be run from nativeLibraryDir (Android 10+ does not run files the app wrote itself).
    packaging { jniLibs { useLegacyPackaging = true } }

    buildTypes {
        release {
            isMinifyEnabled = false
            // F-Droid signs with its own key; a local release build uses the debug key unless one is configured.
            signingConfig = signingConfigs.getByName("debug")
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

