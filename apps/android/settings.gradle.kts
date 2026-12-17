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

rootProject.name = "PebbleRemoteDesktop"
include(":app")
