import java.io.FileInputStream
import java.util.Properties

plugins {
    id("com.android.application")
    // The Flutter Gradle Plugin must be applied after the Android and Kotlin Gradle plugins.
    id("dev.flutter.flutter-gradle-plugin")
}

// Optional release signing: android/key.properties is written by CI from repository secrets
// (ANDROID_KEYSTORE_BASE64, ANDROID_KEYSTORE_PASSWORD, ANDROID_KEY_ALIAS, ANDROID_KEY_PASSWORD)
// and is never committed. Without it release builds fall back to the debug keystore.
val keystoreProperties = Properties()
val keystorePropertiesFile = rootProject.file("key.properties")
val hasReleaseKeystore = keystorePropertiesFile.exists()
if (hasReleaseKeystore) {
    FileInputStream(keystorePropertiesFile).use { keystoreProperties.load(it) }
}

android {
    namespace = "com.thodstein.omnicinema"
    compileSdk = flutter.compileSdkVersion
    ndkVersion = flutter.ndkVersion

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    defaultConfig {
        applicationId = "com.thodstein.omnicinema"
        // Android 9+ (API 28) is supported for phones and Android TV. The bundled
        // sing-box libbox VPN engine (NahemVPN/RoadShield build) itself requires
        // API 29 and arm64-v8a, so VpnBridge reports "unsupported" elsewhere.
        minSdk = 28
        targetSdk = flutter.targetSdkVersion
        versionCode = flutter.versionCode
        versionName = flutter.versionName
    }

    signingConfigs {
        // HarmonyOS/Huawei package analyzers read the signer certificate from the
        // JAR (V1) signature, while Android 7+ verifies V2/V3. Keep all three
        // schemes enabled for every release APK.
        getByName("debug") {
            enableV1Signing = true
            enableV2Signing = true
            enableV3Signing = true
        }
        if (hasReleaseKeystore) {
            create("release") {
                keyAlias = keystoreProperties.getProperty("keyAlias")
                keyPassword = keystoreProperties.getProperty("keyPassword")
                storeFile = file(keystoreProperties.getProperty("storeFile"))
                storePassword = keystoreProperties.getProperty("storePassword")
                enableV1Signing = true
                enableV2Signing = true
                enableV3Signing = true
            }
        }
    }

    buildTypes {
        release {
            signingConfig =
                if (hasReleaseKeystore) {
                    signingConfigs.getByName("release")
                } else {
                    signingConfigs.getByName("debug")
                }
        }
    }

    packaging {
        jniLibs {
            // libbox.aar carries libgojni.so (sing-box + AmneziaWG, arm64-v8a only).
            // libomnicinema_hub.so is the embedded full Go Hub per ABI and
            // libtorrserver.so is the embedded TorrServer engine (RAM streaming);
            // keep both extracted (executable from nativeLibraryDir) and unstripped.
            useLegacyPackaging = true
            keepDebugSymbols += "**/libomnicinema_hub.so"
            keepDebugSymbols += "**/libtorrserver.so"
        }
    }
}

kotlin {
    compilerOptions {
        jvmTarget = org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17
    }
}

dependencies {
    implementation("androidx.core:core-ktx:1.15.0")
    // Android TV home-screen launcher channels (TvContractCompat, PreviewChannel, ChannelLogoUtils).
    implementation("androidx.tvprovider:tvprovider:1.1.0")
    // Built-in VPN engine: sing-box libbox (v1.15 + AmneziaWG), ported from the NahemVPN project.
    implementation(files("libs/libbox.aar"))
}

flutter {
    source = "../.."
}
