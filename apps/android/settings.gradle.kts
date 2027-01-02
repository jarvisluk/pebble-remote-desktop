pluginManagement {
    repositories {
        google {
            content {
                includeGroupByRegex("com\\.android.*")
                includeGroupByRegex("com\\.google.*")
                includeGroupByRegex("androidx.*")
            }
        }
        mavenCentral()
        gradlePluginPortal()
    }
}

dependencyResolutionManagement {
    repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
    repositories {
        google()
        mavenCentral()
    }
}

buildCache {
    local {
        val cacheDir = providers.environmentVariable("PEBBLE_GRADLE_BUILD_CACHE_DIR").orNull
            ?.takeIf { it.isNotBlank() }
            ?: providers.environmentVariable("XDG_CACHE_HOME").orNull
                ?.takeIf { it.isNotBlank() }
                ?.let { "$it/pebble-remote-desktop-gradle-build-cache" }
            ?: "${System.getProperty("user.home")}/.cache/pebble-remote-desktop-gradle-build-cache"
        directory = file(cacheDir)
        isEnabled = true
        isPush = true
    }
}

val pebbleKitDir = providers.environmentVariable("PEBBLE_KIT_DIR").orNull
    ?.takeIf { it.isNotBlank() }
    ?.let { file(it) }
    ?: rootDir.parentFile.parentFile.parentFile.resolve("pebble-kit")
val pebbleDesktopKitDir = pebbleKitDir.resolve("sdk/android/pebble-desktop-kit")
check(pebbleDesktopKitDir.isDirectory) {
    "Missing pebble-desktop-kit at $pebbleDesktopKitDir. Set PEBBLE_KIT_DIR to your pebble-kit checkout."
}

rootProject.name = "PebbleRemoteDesktop"
include(":app")
include(":pebble-desktop-kit")
project(":pebble-desktop-kit").projectDir = pebbleDesktopKitDir
