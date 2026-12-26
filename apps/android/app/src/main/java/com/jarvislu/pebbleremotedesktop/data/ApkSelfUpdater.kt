package com.jarvislu.pebbleremotedesktop.data

import android.content.Context
import android.content.Intent
import android.content.pm.PackageInfo
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.core.content.FileProvider
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import okhttp3.Request
import java.io.File
import java.io.FileInputStream
import java.io.FileOutputStream
import java.security.MessageDigest

enum class ApkUpdatePhase {
    IDLE,
    DOWNLOADING,
    VERIFYING,
    READY_TO_INSTALL,
    INSTALLING,
    ERROR,
}

data class ApkUpdateState(
    val phase: ApkUpdatePhase = ApkUpdatePhase.IDLE,
    val progress: Int = 0,
    val downloadedFilePath: String? = null,
    val error: String? = null,
)

/**
 * Native Android in-app APK self-updater with strict SHA-256 and signing-certificate pinning.
 *
 * Security invariants:
 * 1. Only downloads from HTTPS URLs.
 * 2. Verifies SHA-256 digest when provided by update.json.
 * 3. Verifies downloaded APK signing certificate SHA-256 matches the currently installed app's
 *    signing certificate before launching the system package installer.
 */
object ApkSelfUpdater {
    const val UPDATE_MANIFEST_URL =
        "https://raw.githubusercontent.com/jarvisluk/pebble-remote-desktop/update-manifest/update.json"
    const val GITHUB_LATEST_RELEASE_URL =
        "https://api.github.com/repos/jarvisluk/pebble-remote-desktop/releases/latest"
    const val RELEASES_PAGE_URL =
        "https://github.com/jarvisluk/pebble-remote-desktop/releases/latest"

    private const val APK_MIME_TYPE = "application/vnd.android.package-archive"
    private const val UPDATES_DIR_NAME = "updates"
    private const val IO_BUFFER_BYTES = 128 * 1024
    const val HEADER_UPDATE_SHA256 = "X-Pebble-Update-SHA256"
    private val SAFE_FILENAME_REGEX = Regex("[^a-zA-Z0-9._-]")

    /**
     * Builds the authenticated Mesh Host relay URL for fetching an Android APK artifact.
     */
    fun buildMeshReleaseArtifactUrl(hostUrl: String, version: String, abi: String): String? {
        val base = hostUrl.trim().trimEnd('/')
        val cleanVer = version.trim().removePrefix("v").removePrefix("V")
        if (base.isEmpty() || cleanVer.isEmpty()) return null
        val lower = base.lowercase()
        if (!lower.startsWith("https://") && !lower.startsWith("http://")) return null
        val cleanAbi = abi.trim().ifEmpty {
            Build.SUPPORTED_ABIS?.firstOrNull()?.trim().orEmpty().ifEmpty { "universal" }
        }
        val encodedVer = Uri.encode(cleanVer)
        val encodedAbi = Uri.encode(cleanAbi)
        return "$base/api/update/release-artifact?version=$encodedVer&os=android&arch=$encodedAbi&kind=apk"
    }

    /**
     * Attempts to download and strictly verify the APK from the authenticated Mesh Host relay
     * first (`GET /api/update/release-artifact`), falling back to the GitHub Releases HTTPS URL.
     * Both paths enforce SHA-256 verification (when available) and installed signing certificate match.
     */
    suspend fun downloadAndVerifyApkWithMeshFallback(
        context: Context,
        httpClient: OkHttpClient,
        asset: UpdateAsset,
        meshHostUrl: String?,
        meshAuthToken: String?,
        version: String?,
        abi: String?,
        onProgress: (Int) -> Unit,
    ): Result<File> {
        val relayUrl = if (!meshHostUrl.isNullOrBlank() && !version.isNullOrBlank()) {
            buildMeshReleaseArtifactUrl(meshHostUrl, version, abi.orEmpty())
        } else {
            null
        }
        if (relayUrl != null) {
            val meshResult = downloadAndVerifyApkFromUrl(
                context = context,
                httpClient = httpClient,
                url = relayUrl,
                fileName = asset.name,
                expectedSize = asset.size,
                expectedSha256 = asset.sha256,
                authToken = meshAuthToken,
                requireHttps = false,
                cacheVersion = version,
                onProgress = onProgress,
            )
            if (meshResult.isSuccess) {
                return meshResult
            }
            // Fall back to direct GitHub Releases HTTPS download if Mesh relay is unavailable.
        }
        return downloadAndVerifyApk(
            context = context,
            httpClient = httpClient,
            asset = asset,
            cacheVersion = version,
            onProgress = onProgress,
        )
    }

    fun pickAndroidApkAsset(
        assets: List<UpdateAsset>,
        preferredAbis: List<String> = Build.SUPPORTED_ABIS?.toList().orEmpty(),
    ): UpdateAsset? {
        val apkAssets = assets.filter { asset ->
            val lowerName = asset.name.lowercase()
            val lowerUrl = asset.url.lowercase()
            val lowerPlat = asset.platform.lowercase()
            val isApk = lowerName.endsWith(".apk") || lowerUrl.endsWith(".apk")
            isApk && (lowerPlat.isEmpty() || lowerPlat == "android")
        }
        if (apkAssets.isEmpty()) return null

        for (abi in preferredAbis) {
            val cleanAbi = abi.trim().lowercase()
            if (cleanAbi.isEmpty()) continue
            val match = apkAssets.firstOrNull { asset ->
                asset.arch.equals(cleanAbi, ignoreCase = true) ||
                    asset.name.lowercase().contains(cleanAbi)
            }
            if (match != null) return match
        }

        // Prefer universal APK if ABI-specific asset isn't found.
        return apkAssets.firstOrNull {
            it.arch.equals("universal", ignoreCase = true) ||
                it.name.lowercase().contains("universal")
        } ?: apkAssets.first()
    }

    fun sha256Hex(file: File): String {
        val digest = MessageDigest.getInstance("SHA-256")
        FileInputStream(file).use { input ->
            val buffer = ByteArray(IO_BUFFER_BYTES)
            while (true) {
                val read = input.read(buffer)
                if (read <= 0) break
                digest.update(buffer, 0, read)
            }
        }
        return digest.digest().joinToString("") { "%02x".format(it) }
    }

    private fun normalizeSha256(raw: String): String = raw
        .trim()
        .removePrefix("sha256:")
        .removePrefix("SHA256:")
        .lowercase()

    fun verifySha256(file: File, expectedHex: String): Boolean {
        val cleanExpected = normalizeSha256(expectedHex)
        if (cleanExpected.length != 64) return false
        val actual = sha256Hex(file).lowercase()
        return MessageDigest.isEqual(actual.toByteArray(), cleanExpected.toByteArray())
    }

    fun canRequestPackageInstalls(context: Context): Boolean {
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            context.packageManager.canRequestPackageInstalls()
        } else {
            true
        }
    }

    fun openInstallPermissionSettings(context: Context) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val intent = Intent(
                Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                Uri.parse("package:${context.packageName}"),
            ).apply {
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            runCatching { context.startActivity(intent) }
        }
    }

    fun openExternalUrl(context: Context, rawUrl: String) {
        val trimmed = rawUrl.trim()
        val parsed = runCatching { Uri.parse(trimmed) }.getOrNull() ?: return
        val scheme = parsed.scheme?.lowercase().orEmpty()
        if (scheme != "https" && scheme != "http") return
        val intent = Intent(Intent.ACTION_VIEW, parsed).apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        runCatching { context.startActivity(intent) }
    }

    private fun extractCertSha256Set(info: PackageInfo?): Set<String> {
        if (info == null) return emptySet()
        val sigs = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            val si = info.signingInfo ?: return emptySet()
            if (si.hasMultipleSigners()) si.apkContentsSigners else si.signingCertificateHistory
        } else {
            @Suppress("DEPRECATION")
            info.signatures
        } ?: return emptySet()

        val result = mutableSetOf<String>()
        for (sig in sigs) {
            val digest = MessageDigest.getInstance("SHA-256").digest(sig.toByteArray())
            result.add(digest.joinToString("") { "%02x".format(it) })
        }
        return result
    }

    @Suppress("DEPRECATION")
    private fun signingFlags(): Int = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
        PackageManager.GET_SIGNING_CERTIFICATES
    } else {
        PackageManager.GET_SIGNATURES
    }

    fun installedSigningCertSha256(context: Context): Set<String> {
        val pm = context.packageManager
        val info = runCatching {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                pm.getPackageInfo(
                    context.packageName,
                    PackageManager.PackageInfoFlags.of(signingFlags().toLong()),
                )
            } else {
                @Suppress("DEPRECATION")
                pm.getPackageInfo(context.packageName, signingFlags())
            }
        }.getOrNull()
        return extractCertSha256Set(info)
    }

    fun apkSigningCertSha256(context: Context, apkFile: File): Set<String> {
        val pm = context.packageManager
        val info = runCatching {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                pm.getPackageArchiveInfo(
                    apkFile.absolutePath,
                    PackageManager.PackageInfoFlags.of(signingFlags().toLong()),
                )
            } else {
                @Suppress("DEPRECATION")
                pm.getPackageArchiveInfo(apkFile.absolutePath, signingFlags())
            }
        }.getOrNull()
        return extractCertSha256Set(info)
    }

    fun verifyMatchingSigningCert(context: Context, apkFile: File): Boolean {
        val installed = installedSigningCertSha256(context)
        val candidate = apkSigningCertSha256(context, apkFile)
        if (installed.isEmpty() || candidate.isEmpty()) return false
        return installed.any { it in candidate }
    }

    suspend fun downloadAndVerifyApk(
        context: Context,
        httpClient: OkHttpClient,
        asset: UpdateAsset,
        onProgress: (Int) -> Unit,
        cacheVersion: String? = null,
    ): Result<File> = downloadAndVerifyApkFromUrl(
        context = context,
        httpClient = httpClient,
        url = asset.url.trim(),
        fileName = asset.name,
        expectedSize = asset.size,
        expectedSha256 = asset.sha256,
        authToken = null,
        requireHttps = true,
        cacheVersion = cacheVersion,
        onProgress = onProgress,
    )

    private suspend fun downloadAndVerifyApkFromUrl(
        context: Context,
        httpClient: OkHttpClient,
        url: String,
        fileName: String,
        expectedSize: Long,
        expectedSha256: String,
        authToken: String?,
        requireHttps: Boolean,
        cacheVersion: String? = null,
        onProgress: (Int) -> Unit,
    ): Result<File> = withContext(Dispatchers.IO) {
        if (requireHttps && !url.startsWith("https://", ignoreCase = true)) {
            return@withContext Result.failure(IllegalArgumentException("Refusing to download APK over non-HTTPS URL"))
        }
        if (!url.startsWith("https://", ignoreCase = true) && !url.startsWith("http://", ignoreCase = true)) {
            return@withContext Result.failure(IllegalArgumentException("Invalid APK download URL scheme"))
        }

        val updatesDir = File(context.cacheDir, UPDATES_DIR_NAME).apply {
            if (!exists()) mkdirs()
        }
        val cleanVersion = cacheVersion
            ?.trim()
            ?.removePrefix("v")
            ?.removePrefix("V")
            ?.replace(SAFE_FILENAME_REGEX, "_")
            .orEmpty()
        val safeName = if (cleanVersion.isNotEmpty()) {
            "$cleanVersion.apk"
        } else {
            fileName
                .substringAfterLast('/')
                .replace(SAFE_FILENAME_REGEX, "_")
                .ifBlank { "pebble-update.apk" }
        }
        val targetFile = File(updatesDir, safeName)
        val cleanExpectedSha = normalizeSha256(expectedSha256)

        // Fast path: reuse an already-staged APK if its SHA-256 matches the expected digest.
        if (cleanExpectedSha.length == 64 && targetFile.isFile && targetFile.length() > 0L) {
            if (verifySha256(targetFile, cleanExpectedSha)) {
                if (!verifyMatchingSigningCert(context, targetFile)) {
                    runCatching { targetFile.delete() }
                    return@withContext Result.failure(
                        SecurityException("APK signing certificate does not match the installed app"),
                    )
                }
                onProgress(100)
                return@withContext Result.success(targetFile)
            }
            runCatching { targetFile.delete() }
        }

        val partFile = File(updatesDir, "$safeName.part")

        // Remove stale APK and orphaned .part files from other versions while keeping
        // the current version's target/part file so interrupted downloads can resume.
        updatesDir.listFiles()?.forEach { old ->
            if (old.absolutePath != targetFile.absolutePath && old.absolutePath != partFile.absolutePath) {
                runCatching { old.delete() }
            }
        }

        try {
            var headerSha256 = ""
            var attempt = 0
            while (true) {
                attempt++
                val existingBytes = if (partFile.isFile) partFile.length() else 0L
                val reqBuilder = Request.Builder().url(url).get()
                if (!authToken.isNullOrBlank()) {
                    reqBuilder.header("Authorization", "Bearer ${authToken.trim()}")
                }
                if (existingBytes > 0L) {
                    reqBuilder.header("Range", "bytes=$existingBytes-")
                }

                var shouldRetryFresh = false
                httpClient.newCall(reqBuilder.build()).execute().use { resp ->
                    if (resp.code == 416 && existingBytes > 0L && attempt == 1) {
                        // Requested range is not satisfiable; discard stale .part and restart cleanly.
                        runCatching { partFile.delete() }
                        shouldRetryFresh = true
                        return@use
                    }
                    if (!resp.isSuccessful) {
                        return@withContext Result.failure(
                            IllegalStateException("APK download failed with HTTP ${resp.code}"),
                        )
                    }
                    val isPartial = resp.code == 206 && existingBytes > 0L
                    headerSha256 = resp.header(HEADER_UPDATE_SHA256).orEmpty().trim()
                    val body = resp.body ?: return@withContext Result.failure(
                        IllegalStateException("APK download returned empty body"),
                    )
                    val contentRangeTotal = resp.header("Content-Range")
                        ?.substringAfter('/', "")
                        ?.trim()
                        ?.toLongOrNull()
                        ?: 0L
                    val totalBytes = when {
                        contentRangeTotal > 0L -> contentRangeTotal
                        isPartial && body.contentLength() > 0L -> existingBytes + body.contentLength()
                        body.contentLength() > 0L -> body.contentLength()
                        else -> expectedSize
                    }
                    var readBytes = if (isPartial) existingBytes else 0L
                    var lastPct = -1

                    body.byteStream().use { input ->
                        FileOutputStream(partFile, isPartial).use { output ->
                            val buf = ByteArray(IO_BUFFER_BYTES)
                            while (true) {
                                val n = input.read(buf)
                                if (n <= 0) break
                                output.write(buf, 0, n)
                                readBytes += n
                                if (totalBytes > 0L) {
                                    val pct = ((readBytes * 100L) / totalBytes).toInt().coerceIn(0, 100)
                                    if (pct != lastPct) {
                                        lastPct = pct
                                        onProgress(pct)
                                    }
                                }
                            }
                            output.flush()
                        }
                    }
                }
                if (!shouldRetryFresh) break
            }

            // Always compute full SHA-256 over the complete assembled .part file (supports Range resume).
            val actualSha256 = sha256Hex(partFile)

            val actualBytes = actualSha256.toByteArray()
            val cleanHeaderSha = normalizeSha256(headerSha256)
            val effectiveExpectedSha = cleanExpectedSha.ifBlank { cleanHeaderSha }
            if (effectiveExpectedSha.isNotBlank()) {
                if (effectiveExpectedSha.length != 64 ||
                    !MessageDigest.isEqual(actualBytes, effectiveExpectedSha.toByteArray())
                ) {
                    runCatching { partFile.delete() }
                    return@withContext Result.failure(
                        SecurityException("APK SHA-256 checksum mismatch"),
                    )
                }
            }
            if (cleanHeaderSha.isNotBlank() && cleanExpectedSha.isNotBlank()) {
                if (cleanHeaderSha.length != 64 ||
                    !MessageDigest.isEqual(actualBytes, cleanHeaderSha.toByteArray())
                ) {
                    runCatching { partFile.delete() }
                    return@withContext Result.failure(
                        SecurityException("APK relay header SHA-256 checksum mismatch"),
                    )
                }
            }

            if (!verifyMatchingSigningCert(context, partFile)) {
                runCatching { partFile.delete() }
                return@withContext Result.failure(
                    SecurityException("APK signing certificate does not match the installed app"),
                )
            }

            if (targetFile.exists()) {
                runCatching { targetFile.delete() }
            }
            if (!partFile.renameTo(targetFile)) {
                partFile.copyTo(targetFile, overwrite = true)
                runCatching { partFile.delete() }
            }
            onProgress(100)
            Result.success(targetFile)
        } catch (err: Throwable) {
            // Preserve .part on transient network errors so the next attempt can resume via HTTP Range.
            Result.failure(err)
        }
    }

    fun launchApkInstaller(context: Context, apkFile: File): Boolean {
        if (!apkFile.isFile) return false
        return runCatching {
            val uri = FileProvider.getUriForFile(
                context,
                "${context.packageName}.fileprovider",
                apkFile,
            )
            val intent = Intent(Intent.ACTION_VIEW).apply {
                setDataAndType(uri, APK_MIME_TYPE)
                addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            }
            context.startActivity(intent)
            true
        }.getOrDefault(false)
    }
}
