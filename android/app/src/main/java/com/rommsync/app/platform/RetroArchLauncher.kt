package com.rommsync.app.platform

import android.app.ActivityManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Environment
import com.rommsync.app.data.ExternalLaunchSpec
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress

data class RetroArchInstall(
    val packageName: String,
    val label: String,
    val versionName: String,
)

object RetroArchLauncher {
    val KNOWN_PACKAGES = listOf(
        "com.retroarch.aarch64" to "RetroArch 64-bit",
        "com.retroarch" to "RetroArch",
        "com.retroarch.ra32" to "RetroArch 32-bit",
    )

    private const val RETRO_ACTIVITY = "com.retroarch.browser.retroactivity.RetroActivityFuture"
    private const val NETWORK_CMD_PORT = 55355

    fun coreLibraryPath(packageName: String, coreLibretroFile: String, dataDir: String = ""): String {
        if (dataDir.isNotBlank()) {
            return "${dataDir.trimEnd('/')}/cores/$coreLibretroFile"
        }
        return "/data/user/0/$packageName/cores/$coreLibretroFile"
    }

    /**
     * Gracefully terminates a stale RetroArch process via UDP network command (port 55355)
     * when enabled, and issues a best-effort killBackgroundProcesses call.
     * Must be called from a background thread (IO).
     */
    fun gracefulStopIfRunning(context: Context, packageName: String): Boolean {
        var wasRunning = false
        runCatching {
            val addr = InetAddress.getByName("127.0.0.1")
            DatagramSocket().use { socket ->
                socket.soTimeout = 120
                fun probeStatus(): Boolean {
                    return runCatching {
                        val req = "GET_STATUS\n".toByteArray(Charsets.UTF_8)
                        socket.send(DatagramPacket(req, req.size, addr, NETWORK_CMD_PORT))
                        val buf = ByteArray(256)
                        val resp = DatagramPacket(buf, buf.size)
                        socket.receive(resp)
                        resp.length > 0
                    }.getOrDefault(false)
                }

                if (probeStatus()) {
                    wasRunning = true
                    val quit = "QUIT\n".toByteArray(Charsets.UTF_8)
                    socket.send(DatagramPacket(quit, quit.size, addr, NETWORK_CMD_PORT))
                    repeat(12) {
                        Thread.sleep(100L)
                        if (!probeStatus()) {
                            return@repeat
                        }
                    }
                    Thread.sleep(200L)
                }
            }
        }
        runCatching {
            val am = context.getSystemService(Context.ACTIVITY_SERVICE) as? ActivityManager
            am?.killBackgroundProcesses(packageName)
        }
        return wasRunning
    }

    fun externalDirFor(sdcard: String, packageName: String): String {
        val base = sdcard.trimEnd('/')
        return "$base/Android/data/$packageName/files"
    }

    fun defaultConfigPath(sdcard: String, packageName: String): String {
        return "${externalDirFor(sdcard, packageName)}/retroarch.cfg"
    }

    fun detectInstalled(context: Context): List<RetroArchInstall> {
        val pm = context.packageManager
        return KNOWN_PACKAGES.mapNotNull { (pkg, fallbackLabel) ->
            try {
                val info = pm.getPackageInfo(pkg, 0)
                val appLabel = info.applicationInfo?.let { pm.getApplicationLabel(it).toString() } ?: fallbackLabel
                RetroArchInstall(
                    packageName = pkg,
                    label = appLabel,
                    versionName = info.versionName ?: "unknown",
                )
            } catch (_: PackageManager.NameNotFoundException) {
                null
            }
        }
    }

    fun preferredPackage(context: Context, overridePkg: String? = null): String? {
        val installed = detectInstalled(context)
        if (!overridePkg.isNullOrBlank() && installed.any { it.packageName == overridePkg }) {
            return overridePkg
        }
        return installed.firstOrNull()?.packageName
    }

    fun buildOpenAppIntent(context: Context, packageName: String): Intent? {
        return context.packageManager.getLaunchIntentForPackage(packageName)?.apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)
        }
    }

    fun buildConfigOnlyIntent(
        context: Context,
        packageName: String,
        configFilePath: String,
        emptyRomForReset: Boolean = false,
    ): Intent {
        val pm = context.packageManager
        val appInfo = pm.getApplicationInfo(packageName, 0)
        val sdcard = Environment.getExternalStorageDirectory().absolutePath
        val retroExternalDir = externalDirFor(sdcard, packageName)
        return Intent(Intent.ACTION_MAIN).apply {
            component = ComponentName(packageName, RETRO_ACTIVITY)
            if (emptyRomForReset) {
                putExtra("ROM", "")
            }
            putExtra("CONFIGFILE", configFilePath)
            putExtra("DATADIR", appInfo.dataDir)
            putExtra("APK", appInfo.sourceDir)
            putExtra("SDCARD", sdcard)
            putExtra("EXTERNAL", retroExternalDir)
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
    }

    fun buildLaunchIntent(
        context: Context,
        spec: ExternalLaunchSpec,
        packageName: String,
        quitOnFocusLoss: Boolean = true,
    ): Intent {
        val pm = context.packageManager
        val appInfo = pm.getApplicationInfo(packageName, 0)
        val sdcard = Environment.getExternalStorageDirectory().absolutePath
        val retroExternalDir = externalDirFor(sdcard, packageName)
        val configFile = spec.configFilePath.ifBlank { defaultConfigPath(sdcard, packageName) }
        val corePath = coreLibraryPath(packageName, spec.coreLibretroFile, appInfo.dataDir)

        return Intent(Intent.ACTION_MAIN).apply {
            component = ComponentName(packageName, RETRO_ACTIVITY)
            putExtra("ROM", spec.romPath)
            putExtra("LIBRETRO", corePath)
            putExtra("CONFIGFILE", configFile)
            putExtra("DATADIR", appInfo.dataDir)
            putExtra("APK", appInfo.sourceDir)
            putExtra("SDCARD", sdcard)
            putExtra("EXTERNAL", retroExternalDir)
            if (quitOnFocusLoss) {
                putExtra("QUITFOCUS", true)
            }
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
    }
}
